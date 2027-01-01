package ops

import (
	"strings"

	"github.com/cpars-innovation/cpicli/internal/output"
	"github.com/cpars-innovation/cpicli/pkg/cpi"
	"github.com/cpars-innovation/cpicli/pkg/mask"
	"github.com/cpars-innovation/cpicli/pkg/pdrepo"
)

// PDStringsText is String.properties with the string parameters of a partner,
// one per line. The value of a name that looks like a secret is masked.
func PDStringsText(params []cpi.StringParameter) string {
	shown := make([]cpi.StringParameter, 0, len(params))
	for _, p := range params {
		if mask.Default().Sensitive(p.ID) {
			p.Value = mask.Dots
		}
		shown = append(shown, p)
	}
	return pdrepo.FormatStrings(shown)
}

// PDStringEdit is a line of String.properties that was added, changed or removed.
type PDStringEdit struct {
	ID     string `json:"id"`
	Value  string `json:"value"`
	New    bool   `json:"new,omitempty"`
	Remove bool   `json:"remove,omitempty"`
}

// PDStringEdits is what an edited String.properties changes: before is the
// result of PDStringsText, after the edited text. Lines that stayed are no
// edits. It fails for a line without =, a name twice and a masked value that
// was put elsewhere.
func PDStringEdits(before, after string) ([]PDStringEdit, error) {
	old := map[string]string{}
	for _, p := range pdrepo.ParseStrings(before, "") {
		old[p.ID] = p.Value
	}
	for i, line := range strings.Split(after, "\n") {
		line = strings.TrimSpace(line)
		if id, _, ok := strings.Cut(line, "="); line != "" && !strings.HasPrefix(line, "#") && (!ok || id == "" || id != strings.TrimSpace(id)) {
			return nil, output.Usagef("line %d is not of the form name=value", i+1)
		}
	}
	out := []PDStringEdit{}
	seen := map[string]bool{}
	for _, p := range pdrepo.ParseStrings(after, "") {
		if seen[p.ID] {
			return nil, output.Usagef("%s is there twice", p.ID)
		}
		seen[p.ID] = true
		was, there := old[p.ID]
		if there && was == p.Value {
			continue
		}
		if strings.Contains(p.Value, mask.Dots) {
			return nil, output.Usagef("%s holds the masked value %s: set the real value", p.ID, mask.Dots)
		}
		out = append(out, PDStringEdit{ID: p.ID, Value: p.Value, New: !there})
	}
	for _, p := range pdrepo.ParseStrings(before, "") {
		if !seen[p.ID] {
			out = append(out, PDStringEdit{ID: p.ID, Remove: true})
		}
	}
	return out, nil
}
