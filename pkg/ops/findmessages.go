package ops

import (
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/cpars-innovation/cpicli/internal/output"
	"github.com/cpars-innovation/cpicli/pkg/cpi"
	"github.com/cpars-innovation/cpicli/pkg/httpclnt"
)

// The IDs every message has or can have, by the names MatchedBy gives them.
const (
	MatchMessageID     = "messageId"
	MatchCorrelationID = "correlationId"
	MatchApplicationID = "applicationMessageId"
)

// A FindMessages is one request for each value in each field.
const (
	maxSearchHeaders = 10
	maxSearchTerms   = 5
)

// headersOfIDs are the headers that hold the IDs while a message is processed
// (lower case), for a search by one of them.
var headersOfIDs = map[string]string{
	"sap_messageprocessinglogid": MatchMessageID, "messageguid": MatchMessageID, "messageid": MatchMessageID,
	"sap_mplcorrelationid": MatchCorrelationID, "correlationid": MatchCorrelationID,
	"sap_applicationid": MatchApplicationID, "applicationmessageid": MatchApplicationID, "applicationid": MatchApplicationID,
}

var reMessageGUID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// searchWord is a word with the space before it, or space at the end.
var searchWord = regexp.MustCompile(`\s*\S+|\s+$`)

// emptyValue is a name without its value; "abc=" can be a value of its own.
var emptyValue = regexp.MustCompile(`^([A-Za-z_][\w.-]*)\s+=$`)

var namedValue = regexp.MustCompile(`^([A-Za-z_][\w.-]*)\s*=\s*([^=\s].*)$`)

// FoundMessage is a message of FindMessages.
type FoundMessage struct {
	MessageLog
	// MatchedBy are the fields with the value: MatchMessageID,
	// MatchCorrelationID, MatchApplicationID or a custom header's name.
	MatchedBy []string `json:"matchedBy"`
}

// FoundMessages is the result of FindMessages, newest first.
type FoundMessages struct {
	Messages []FoundMessage `json:"messages"`
	// Searched are the fields that were searched, NotSearched the custom
	// headers that were not: this tenant cannot search them.
	Searched    []string `json:"searched"`
	NotSearched []string `json:"notSearched,omitempty"`
}

// searchTerm is one value and where to look for it.
type searchTerm struct {
	value   string
	fields  []string // Match… constants
	headers []string
}

// searchTerms reads a search: alternatives (or) of terms that must all match
// (and). Quotes keep a value with these words together.
func searchTerms(text string, headers []string) ([][]searchTerm, error) {
	var parts, joins []string // joins[i] stands before parts[i+1]
	var part strings.Builder
	quoted := false
	for _, word := range searchWord.FindAllString(text, -1) {
		if w := strings.ToLower(strings.TrimSpace(word)); !quoted && (w == "and" || w == "or") {
			parts, joins = append(parts, part.String()), append(joins, w)
			part.Reset()
			continue
		}
		quoted = quoted != (strings.Count(word, `"`)%2 == 1)
		part.WriteString(word)
	}
	parts = append(parts, part.String())

	all := [][]searchTerm{nil}
	for i, p := range parts {
		if i > 0 && joins[i-1] == "or" {
			all = append(all, nil)
		}
		t := searchTerm{value: strings.TrimSpace(p), fields: []string{MatchMessageID, MatchCorrelationID, MatchApplicationID}, headers: headers}
		if m := namedValue.FindStringSubmatch(t.value); m != nil {
			t.value = strings.TrimSpace(m[2])
			if id, ok := headersOfIDs[strings.ToLower(m[1])]; ok {
				t.fields, t.headers = []string{id}, nil
			} else {
				t.fields, t.headers = nil, []string{m[1]}
			}
		}
		if m := emptyValue.FindStringSubmatch(t.value); m != nil {
			return nil, output.Usagef("a value to find is required after %q", m[1]+" =")
		}
		if n := len(t.value); n > 1 && t.value[0] == '"' && t.value[n-1] == '"' {
			t.value = t.value[1 : n-1]
		}
		if t.value == "" {
			return nil, output.Usagef("a value to find is required, also on both sides of \"and\" and \"or\"")
		}
		if !reMessageGUID.MatchString(t.value) {
			t.fields = slices.DeleteFunc(t.fields, func(f string) bool { return f == MatchMessageID })
		}
		all[len(all)-1] = append(all[len(all)-1], t)
	}
	if len(parts) > maxSearchTerms {
		return nil, output.Usagef("at most %d values can be combined", maxSearchTerms)
	}
	return all, nil
}

// FindMessages returns the messages with a value as message, correlation or
// application message ID or in one of the custom header properties named.
// "name = value" searches that one field only, a custom header or an ID by its
// SAP header such as SAP_ApplicationID. Searches are combined with "and" and
// "or"; "and" binds closer. Values must match as a whole. The tenant answers
// one field at a time, so they are combined here.
func FindMessages(exe *httpclnt.HTTPExecuter, text string, headers []string) (*FoundMessages, error) {
	var names []string
	for _, h := range headers {
		if h = strings.TrimSpace(h); h != "" && !slices.Contains(names, h) {
			names = append(names, h)
		}
	}
	if len(names) > maxSearchHeaders {
		return nil, output.Usagef("at most %d custom headers can be searched at once", maxSearchHeaders)
	}
	all, err := searchTerms(text, names)
	if err != nil {
		return nil, err
	}

	// each field and value is asked for once
	type question struct{ field, header, value string }
	type answer struct {
		logs    []cpi.MessageLog
		refused bool
	}
	var questions []question
	ask := func(q question) {
		if !slices.Contains(questions, q) {
			questions = append(questions, q)
		}
	}
	for _, t := range slices.Concat(all...) {
		for _, f := range t.fields {
			ask(question{field: f, value: t.value})
		}
		for _, h := range t.headers {
			ask(question{header: h, value: t.value})
		}
	}
	mpl := cpi.NewMessageLogs(exe)
	answers := make([]answer, len(questions))
	err = atOnce(len(questions), func(i int) (err error) {
		q, a := questions[i], &answers[i]
		switch q.field {
		case "":
			a.logs, err = mpl.FindByCustomHeader(q.header, q.value)
			if err != nil && headerSearchUnavailable(err) {
				a.refused, err = true, nil
			}
		case MatchMessageID:
			var l *cpi.MessageLog
			if l, err = mpl.Get(q.value); l != nil {
				a.logs = []cpi.MessageLog{*l}
			}
		case MatchCorrelationID:
			a.logs, _, err = mpl.Query(cpi.MessageLogQuery{CorrelationID: q.value, Top: MaxMessageLogs})
		default:
			a.logs, _, err = mpl.Query(cpi.MessageLogQuery{ApplicationMessageID: q.value, Top: MaxMessageLogs})
		}
		return err
	})
	if err != nil {
		return nil, err
	}

	res := &FoundMessages{Messages: []FoundMessage{}, Searched: []string{}}
	add := func(list []string, s string) []string {
		if slices.Contains(list, s) {
			return list
		}
		return append(list, s)
	}
	logs := map[string]cpi.MessageLog{}
	matched := func(t searchTerm) map[string][]string { // message -> fields
		found := map[string][]string{}
		for i, q := range questions {
			if q.value != t.value || !slices.Contains(t.fields, q.field) && !slices.Contains(t.headers, q.header) {
				continue
			}
			name := q.field + q.header // one of them is empty
			if answers[i].refused {
				res.NotSearched = add(res.NotSearched, name)
				continue
			}
			res.Searched = add(res.Searched, name)
			for _, l := range answers[i].logs {
				logs[l.MessageGuid] = l
				found[l.MessageGuid] = append(found[l.MessageGuid], name)
			}
		}
		return found
	}
	hits := map[string][]string{}
	for _, terms := range all {
		both := matched(terms[0])
		for _, t := range terms[1:] {
			next := matched(t)
			for id := range both {
				if next[id] == nil {
					delete(both, id)
					continue
				}
				for _, f := range next[id] {
					both[id] = add(both[id], f)
				}
			}
		}
		for id, by := range both {
			for _, f := range by {
				hits[id] = add(hits[id], f)
			}
		}
	}
	for id, by := range hits {
		res.Messages = append(res.Messages, FoundMessage{toMessageLog(logs[id]), by})
	}
	sort.Slice(res.Messages, func(i, j int) bool {
		a, b := res.Messages[i].MessageLog, res.Messages[j].MessageLog
		if !logEnd(a).Equal(logEnd(b)) {
			return logEnd(a).After(logEnd(b))
		}
		return a.MessageGuid < b.MessageGuid
	})
	return res, nil
}
