package secretscan

import (
	"path"
	"strings"
)

// FileHit is security material in a line of a file.
type FileHit struct {
	Line int    `json:"line"` // from 1; 0 when only the whole file tells
	Key  string `json:"key,omitempty"`
	Hit
}

// InFile checks a text file of an artifact: properties by key and value,
// scripts line by line, anything else as free text.
func InFile(name, text string) []FileHit {
	var out []FileHit
	lines := strings.Split(text, "\n")
	switch {
	case path.Ext(name) == ".prop" || path.Ext(name) == ".properties":
		for i, l := range lines {
			if t := strings.TrimSpace(l); t == "" || t[0] == '#' || t[0] == '!' {
				continue
			}
			key, value, _ := strings.Cut(l, "=")
			value = strings.NewReplacer(`\:`, ":", `\=`, "=", `\ `, " ", `\#`, "#", `\\`, `\`).Replace(strings.TrimSpace(value))
			if h := Value(strings.TrimSpace(key), value); h != nil {
				out = append(out, FileHit{Line: i + 1, Key: strings.TrimSpace(key), Hit: *h})
			}
		}
		return out
	case IsScript(name):
		for i, l := range lines {
			if kind, hit := LineSecret(name, strings.TrimSuffix(l, "\r")); hit {
				out = append(out, FileHit{Line: i + 1, Hit: Hit{Kind: kind, Reason: "a secret written into the script", Fingerprint: Fingerprint(strings.TrimSpace(l))}})
				lines[i] = "" // reported
			}
		}
	}
	for _, h := range Text(strings.Join(lines, "\n")) {
		out = append(out, FileHit{Hit: h})
	}
	return out
}

// NewInFile is InFile without what before, the file's earlier text, has too.
func NewInFile(name, before, text string) []FileHit {
	old := map[string]bool{}
	for _, h := range InFile(name, before) {
		old[h.Fingerprint] = true
	}
	var out []FileHit
	for _, h := range InFile(name, text) {
		if !old[h.Fingerprint] {
			out = append(out, h)
		}
	}
	return out
}
