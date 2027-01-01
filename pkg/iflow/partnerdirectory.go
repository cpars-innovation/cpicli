package iflow

import (
	"regexp"
	"strings"
)

// PDRef is a reference to a Partner Directory parameter.
type PDRef struct {
	// Pid is the partner ID, as written: it may be an expression
	// (${property.partner}), and it is empty when a script passes a variable.
	Pid string
	ID  string
	// Kind is Binary or String, empty when a script does not say it here.
	Kind string
}

// Dynamic reports whether the partner ID is known only at runtime.
func (r PDRef) Dynamic() bool { return r.Pid == "" || isExpression(r.Pid) }

// DynamicID reports whether the parameter ID is known only at runtime.
func (r PDRef) DynamicID() bool { return isExpression(r.ID) }

func isExpression(s string) bool { return strings.Contains(s, "${") || strings.Contains(s, "{{") }

var (
	// pd:<PID>:<ID>:<Binary|String>, in settings of a flow and in scripts
	pdAddress = regexp.MustCompile(`\bpd:([^:\s"'<>]+):([^:\s"'<>]+):(Binary|String)\b`)
	// PartnerDirectoryService.getParameter(id, pid, type)
	pdParameter = regexp.MustCompile(`\bgetParameter\(\s*["']([^"'\n]+)["']\s*,\s*(?:["']([^"'\n]+)["']|[^,)]+)`)
)

// PDRefs finds the Partner Directory references in a setting or a script, in
// the order of the text. Of a script's getParameter calls only those with a
// literal parameter ID are found.
func PDRefs(text string) []PDRef {
	var out []PDRef
	for _, m := range pdAddress.FindAllStringSubmatch(text, -1) {
		out = append(out, PDRef{m[1], m[2], m[3]})
	}
	for _, m := range pdParameter.FindAllStringSubmatch(text, -1) {
		out = append(out, PDRef{Pid: m[2], ID: m[1]})
	}
	return out
}
