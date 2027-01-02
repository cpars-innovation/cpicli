package content

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"github.com/cpars-innovation/cpicli/pkg/atomicfile"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// ParametersFile is the externalised configuration of an integration flow.
const ParametersFile = "src/main/resources/parameters.prop"

// propEntry is one logical line of a properties file (continuation lines
// included) with its key.
type propEntry struct {
	key   string
	lines []string
}

// splitProperties returns the logical lines of a properties file; comment
// and blank lines have an empty key and isComment set.
func splitProperties(data string) (entries []propEntry, comments []string) {
	lines := strings.Split(strings.TrimSuffix(data, "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimLeft(line, " \t\f")
		if trimmed == "" || trimmed[0] == '#' || trimmed[0] == '!' {
			comments = append(comments, line)
			continue
		}
		e := propEntry{key: propKey(trimmed), lines: []string{line}}
		for continues(lines[i]) && i+1 < len(lines) {
			i++
			e.lines = append(e.lines, lines[i])
		}
		entries = append(entries, e)
	}
	return entries, comments
}

// continues reports whether a line ends with an odd number of backslashes.
func continues(line string) bool {
	n := 0
	for i := len(line) - 1; i >= 0 && line[i] == '\\'; i-- {
		n++
	}
	return n%2 == 1
}

// propKey is the raw (escaped) key: up to the first unescaped '=', ':' or
// whitespace.
func propKey(line string) string {
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\\':
			i++
		case '=', ':', ' ', '\t', '\f':
			return line[:i]
		}
	}
	return line
}

// NormalizeProperties makes a parameters.prop stable between downloads, as
// the earlier importPackages did: comment lines that contain ':' (the
// timestamp java.util.Properties writes, "#Thu Oct 08 14:11:02 UTC 2026")
// and blank lines are dropped, other comment lines (such as "#") are kept
// at the top in their order, and the entries are sorted by key (stable, so
// duplicate keys keep their order). Lines end with LF.
func NormalizeProperties(data []byte) []byte {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	entries, comments := splitProperties(text)
	var out []string
	for _, c := range comments {
		if strings.TrimSpace(c) == "" || strings.Contains(c, ":") {
			continue
		}
		out = append(out, c)
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
	for _, e := range entries {
		out = append(out, e.lines...)
	}
	if len(out) == 0 {
		return nil
	}
	return []byte(strings.Join(out, "\n") + "\n")
}

// PropertiesEqual compares two properties files by their entries,
// regardless of order, comments and blank lines.
func PropertiesEqual(a, b []byte) bool {
	norm := func(d []byte) []string {
		entries, _ := splitProperties(strings.ReplaceAll(string(d), "\r\n", "\n"))
		out := make([]string, 0, len(entries))
		for _, e := range entries {
			out = append(out, strings.Join(normalizeLines([]byte(strings.Join(e.lines, "\n")), ""), "\n"))
		}
		sort.Strings(out)
		return out
	}
	return equalLines(norm(a), norm(b))
}

// NormalizeParametersFile rewrites parameters.prop and metainfo.prop of
// dir with NormalizeProperties (a missing file: nothing to do).
func NormalizeParametersFile(dir string) error {
	for _, rel := range []string{ParametersFile, MetainfoFile} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		data, err := os.ReadFile(p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if norm := NormalizeProperties(data); !bytes.Equal(norm, data) {
			if err := atomicfile.WriteFile(p, norm, 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

// RestoreProperties returns tenant with the entries of keys taken from local
// where local has them (a key local lacks keeps the tenant's value, e.g. on
// the first snapshot). It undoes configOverrides that a deployment merged
// into parameters.prop. The result is normalized.
func RestoreProperties(tenant, local []byte, keys map[string]bool) []byte {
	te, tc := splitProperties(strings.ReplaceAll(string(tenant), "\r\n", "\n"))
	le, _ := splitProperties(strings.ReplaceAll(string(local), "\r\n", "\n"))
	fromLocal := map[string][]string{}
	for _, e := range le {
		if keys[e.key] {
			fromLocal[e.key] = append(fromLocal[e.key], e.lines...)
		}
	}
	out := append([]string{}, tc...)
	for _, e := range te {
		if _, ok := fromLocal[e.key]; !ok {
			out = append(out, e.lines...)
		}
	}
	for _, lines := range fromLocal {
		out = append(out, lines...)
	}
	return NormalizeProperties([]byte(strings.Join(out, "\n") + "\n"))
}

// MetainfoFile holds the description of an artifact (a properties file).
const MetainfoFile = "metainfo.prop"

// PropdefFile declares the externalised parameters of an integration flow.
const PropdefFile = "src/main/resources/parameters.propdef"

// PropdefNames returns the parameter names declared in
// dir/src/main/resources/parameters.propdef; ok is false when there is no
// propdef (nothing can be said about orphans then).
func PropdefNames(dir string) (names map[string]bool, ok bool, err error) {
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(PropdefFile)))
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	names, err = propdefNames(data)
	if err != nil {
		return nil, false, err
	}
	return names, true, nil
}

func propdefNames(data []byte) (map[string]bool, error) {
	var doc struct {
		Parameters []struct {
			Name string `xml:"name"`
		} `xml:"parameter"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", PropdefFile, err)
	}
	names := map[string]bool{}
	for _, p := range doc.Parameters {
		names[strings.TrimSpace(p.Name)] = true
	}
	return names, nil
}

// PropdefNamesFromZip is PropdefNames for an artifact archive: the
// parameter names its parameters.propdef declares; ok is false when the
// archive has none.
func PropdefNamesFromZip(data []byte) (names map[string]bool, ok bool, err error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, false, err
	}
	var found *zip.File
	for _, f := range zr.File {
		// as an archive is unpacked: backslashes are separators, "./" and
		// "a/../" resolve; "../…" lies outside the archive and is never the
		// flow's propdef (cpicli#91)
		// one leading "/" is the archive's root (cpicli#92)
		name := path.Clean(strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/"))
		if name != PropdefFile {
			continue
		}
		if found != nil {
			return nil, false, fmt.Errorf("the archive has more than one %s (%s, %s)", PropdefFile, found.Name, f.Name)
		}
		found = f
	}
	if found != nil {
		f := found
		rc, err := f.Open()
		if err != nil {
			return nil, false, err
		}
		body, err := io.ReadAll(io.LimitReader(rc, 16<<20))
		rc.Close()
		if err != nil {
			return nil, false, err
		}
		names, err := propdefNames(body)
		return names, err == nil, err
	}
	return nil, false, nil
}

// unescapeKey resolves the escapes of a properties key ("a\ b" -> "a b").
func unescapeKey(raw string) string {
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\\' && i+1 < len(raw) {
			i++
		}
		b.WriteByte(raw[i])
	}
	return b.String()
}

// DropOrphanParameters removes from dir's parameters.prop the keys that
// parameters.propdef does not declare (values the tenant keeps for renamed
// or deleted parameters) and returns them sorted; keep only reports them.
// Without a propdef nothing is removed.
func DropOrphanParameters(dir string, keep bool) ([]string, error) {
	names, ok, err := PropdefNames(dir)
	if err != nil || !ok {
		return nil, err
	}
	p := filepath.Join(dir, filepath.FromSlash(ParametersFile))
	data, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	entries, comments := splitProperties(strings.ReplaceAll(string(data), "\r\n", "\n"))
	var orphans, out []string
	out = append(out, comments...)
	for _, e := range entries {
		if key := unescapeKey(e.key); !names[key] {
			orphans = append(orphans, key)
			if !keep {
				continue
			}
		}
		out = append(out, e.lines...)
	}
	if len(orphans) == 0 {
		return nil, nil
	}
	sort.Strings(orphans)
	if keep {
		return orphans, nil
	}
	return orphans, atomicfile.WriteFile(p, NormalizeProperties([]byte(strings.Join(out, "\n")+"\n")), 0o644)
}

// propLines returns the entries of a properties file as sorted
// "key=value" lines with keys and values unescaped as java.util.Properties
// reads them, so that "a\:b" and "a:b" (the tenant escapes ':' in
// metainfo.prop) compare equal; then normalized like normalizeLines.
func propLines(data []byte) []string {
	entries, _ := splitProperties(strings.ReplaceAll(string(data), "\r\n", "\n"))
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		// join continuation lines: drop the trailing backslash and the
		// next line's leading whitespace
		var b strings.Builder
		for i, l := range e.lines {
			if i > 0 {
				l = strings.TrimLeft(l, " \t\f")
			}
			if i < len(e.lines)-1 {
				l = l[:len(l)-1]
			}
			b.WriteString(l)
		}
		line := strings.TrimLeft(b.String(), " \t\f")
		key := propKey(line)
		rest := strings.TrimLeft(line[len(key):], " \t\f")
		if rest != "" && (rest[0] == '=' || rest[0] == ':') {
			rest = rest[1:]
		}
		out = append(out, unescapeProp(key)+"="+unescapeProp(strings.TrimLeft(rest, " \t\f")))
	}
	sort.Strings(out)
	return normalizeLines([]byte(strings.Join(out, "\n")), "")
}

// unescapeProp resolves the escapes of a properties key or value.
func unescapeProp(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch c := s[i]; c {
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 'f':
			b.WriteByte('\f')
		case 'u':
			var r rune
			if i+4 < len(s) {
				if _, err := fmt.Sscanf(s[i+1:i+5], "%04x", &r); err == nil {
					b.WriteRune(r)
					i += 4
					continue
				}
			}
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// KeepValues is the parameters.prop an artifact gets on another system: the
// keys of source with the values target has for them. added are the keys only
// source has, with source's values, sorted.
func KeepValues(source, target []byte) (merged []byte, added []string) {
	se, _ := splitProperties(strings.ReplaceAll(string(source), "\r\n", "\n"))
	te, _ := splitProperties(strings.ReplaceAll(string(target), "\r\n", "\n"))
	has, keys := map[string]bool{}, map[string]bool{}
	for _, e := range te {
		has[e.key] = true
	}
	for _, e := range se {
		if has[e.key] {
			keys[e.key] = true
		} else {
			added = append(added, e.key)
		}
	}
	sort.Strings(added)
	return RestoreProperties(source, target, keys), added
}
