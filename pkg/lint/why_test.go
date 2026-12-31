package lint

import (
	"context"
	"strings"
	"testing"
)

func TestEveryRuleSaysWhy(t *testing.T) {
	for _, r := range Rules() {
		if len(r.Why) < 20 || !strings.HasSuffix(r.Why, ".") {
			t.Errorf("%s: no reason why it matters: %q", r.ID, r.Why)
		}
	}
	for id := range ruleWhy {
		if _, ok := lintRuleByID[id]; !ok {
			t.Errorf("reason for the unknown rule %s", id)
		}
	}
}

func TestMissingScript(t *testing.T) {
	root := t.TempDir()
	tFlow{pkg: "P", id: "F", steps: []tStep{tScript("S1", "There", "There.groovy"), tScript("S2", "Gone", "Gone.groovy")},
		scripts: map[string]string{"There.groovy": "def x = 1\n"}}.write(t, root)
	res, err := Run(context.Background(), Options{Dir: root})
	if err != nil {
		t.Fatal(err)
	}
	if f := findingsOf(res, "missing-script", "F"); len(f) != 1 || f[0].Element != "S2" || f[0].Severity != SevError {
		t.Errorf("only the step without its file: %+v", f)
	}
}
