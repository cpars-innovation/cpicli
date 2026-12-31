package lint

import (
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
