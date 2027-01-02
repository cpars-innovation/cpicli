package mask

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Kinds of stand-ins: [EMAIL_1] is the first e-mail address of a
// conversation, and the same address is [EMAIL_1] everywhere in it.
const (
	KindEmail    = "EMAIL"
	KindIBAN     = "IBAN"
	KindPhone    = "PHONE"
	KindHost     = "HOST"  // another system: a host name or IPv4 address
	KindValue    = "VALUE" // the value of a field the caller named
	KindName     = "NAME"  // a word the caller named, e.g. a company
	KindFlow     = "FLOW"
	KindArtifact = "ARTIFACT"
	KindPackage  = "PACKAGE"
	KindPartner  = "PARTNER"
)

// detectorKind is the kind of what a detector found.
var detectorKind = map[string]string{DetectEmail: KindEmail, DetectIBAN: KindIBAN, DetectPhone: KindPhone}

var reStandIn = regexp.MustCompile(`\[(?:EMAIL|IBAN|PHONE|HOST|VALUE|NAME|FLOW|ARTIFACT|PACKAGE|PARTNER)_[1-9]\d{0,6}\]`)

// Entry is a stand-in and the value it stands for.
type Entry struct {
	Token string `json:"token"`
	Value string `json:"value"`
}

// PseudonymConfig says what gets a stand-in besides e-mail addresses, phone
// numbers and IBANs.
type PseudonymConfig struct {
	// Hosts: names and addresses of other systems. Public names of standards,
	// as they occur in XML namespaces, stay.
	Hosts bool `json:"hosts,omitempty"`
	// OwnHost is the caller's own tenant, which Hosts leaves as it is.
	OwnHost string `json:"ownHost,omitempty"`
	// Words are replaced wherever they occur, also inside a name and in
	// any case. Shorter than three characters is an error.
	Words []string `json:"words,omitempty"`
	// Fields are names of XML elements, JSON keys and properties whose
	// values are replaced, in any case, e.g. CustomerNumber.
	Fields []string `json:"fields,omitempty"`
	// Names are the IDs and names of artifacts by kind, replaced where they
	// stand as a whole word.
	Names map[string][]string `json:"names,omitempty"`
}

// Pseudonyms replaces values with stand-ins that stay the same within one
// conversation, and puts the values back. The list of values must not leave
// the caller. Pseudonymised data is still personal data.
type Pseudonyms struct {
	masker   *Masker
	hosts    bool
	own      string
	words    *regexp.Regexp
	fields   []*regexp.Regexp
	names    map[string][]name // by the first word
	mu       sync.Mutex
	tokens   map[string]string // kind and value -> token
	values   map[string]string // token -> value
	counters map[string]int    // kind -> number of the last one
}

type name struct{ text, kind string }

var (
	xmlText  = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	jsonText = strings.NewReplacer("&", `\u0026`, "<", `\u003c`, ">", `\u003e`, `"`, `\"`)
)

// NewPseudonyms goes on with the entries and counters of an earlier run; a
// number in counters is not given again, also when its value is gone.
func NewPseudonyms(c PseudonymConfig, known []Entry, counters map[string]int) (*Pseudonyms, error) {
	p := &Pseudonyms{hosts: c.Hosts, own: strings.ToLower(strings.Split(c.OwnHost, ":")[0]), names: map[string][]name{},
		tokens: map[string]string{}, values: map[string]string{}, counters: maps.Clone(counters)}
	if p.counters == nil {
		p.counters = map[string]int{}
	}
	var err error
	if p.masker, err = New(Config{StandIn: func(d, v string) string { return p.Token(detectorKind[d], v) }}); err != nil {
		return nil, err
	}
	for _, e := range known {
		if reStandIn.FindString(e.Token) != e.Token || e.Token == "" {
			continue
		}
		kind, number, _ := strings.Cut(strings.Trim(e.Token, "[]"), "_")
		n, _ := strconv.Atoi(number)
		p.counters[kind] = max(p.counters[kind], n)
		p.values[e.Token] = e.Value
		p.tokens[kind+" "+e.Value] = e.Token
	}
	words := slices.Clone(c.Words)
	slices.SortFunc(words, func(a, b string) int { return len(b) - len(a) }) // the longest first
	for i, w := range words {
		if utf8.RuneCountInString(strings.TrimSpace(w)) < 3 {
			return nil, errShortWord
		}
		words[i] = regexp.QuoteMeta(strings.TrimSpace(w))
	}
	if len(words) > 0 {
		p.words = regexp.MustCompile(`(?i)` + strings.Join(words, "|"))
	}
	for _, f := range c.Fields {
		f = regexp.QuoteMeta(strings.TrimSpace(f))
		if f == "" {
			continue
		}
		p.fields = append(p.fields,
			regexp.MustCompile(`(?i)(<(?:[\w.-]+:)?`+f+`(?:\s[^<>]*)?>)([^<]+)(</)`),
			regexp.MustCompile(`(?i)((?:\\*)"`+f+`\\*"\s*:\s*\\*")([^"\\]+)(\\*")`),
			regexp.MustCompile(`(?i)((?:\\*)"`+f+`\\*"\s*:\s*)(-?\d[\d.]*)([\s,}\]]|$)`),
			// a parameter: "name":"CustomerNumber","value":"4711"
			regexp.MustCompile(`(?i)("(?:name|key|id)"\s*:\s*"`+f+`"\s*,\s*"value"\s*:\s*")([^"\\]+)(")`),
			regexp.MustCompile(`(?im)(^\s*`+f+`\s*[=:]\s*)([^\s"'].*?)(\s*$)`))
	}
	for _, kind := range slices.Sorted(maps.Keys(c.Names)) {
		for _, n := range c.Names[kind] {
			written := []string{n}
			if strings.ContainsAny(n, `&<>"`) { // as XML and JSON write them
				written = append(written, xmlText.Replace(n), jsonText.Replace(n), strings.ReplaceAll(n, `"`, `\"`))
			}
			for _, n := range written {
				if first, l := firstWord(n), p.names[firstWord(n)]; n != "" && !slices.ContainsFunc(l, func(x name) bool { return x.text == n }) {
					p.names[first] = append(l, name{n, kind})
				}
			}
		}
	}
	for _, l := range p.names {
		slices.SortStableFunc(l, func(a, b name) int { return len(b.text) - len(a.text) })
	}
	return p, nil
}

type pseudonymError string

func (e pseudonymError) Error() string { return string(e) }

const errShortWord = pseudonymError("a word to hide needs at least three characters")

// Token is the stand-in for value, a new one when it was not seen before.
func (p *Pseudonyms) Token(kind, value string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if t, ok := p.tokens[kind+" "+value]; ok {
		return t
	}
	p.counters[kind]++
	t := "[" + kind + "_" + strconv.Itoa(p.counters[kind]) + "]"
	p.tokens[kind+" "+value], p.values[t] = t, value
	return t
}

// Text masks secrets like Masker.Text and replaces the rest with stand-ins.
// Text that went through it before stays as it is.
func (p *Pseudonyms) Text(s string) string { return p.Names(p.Values(s)) }

// Values is the first half of Text: secrets, e-mail addresses, phone numbers
// and IBANs. A document that is still to be parsed stays readable.
func (p *Pseudonyms) Values(s string) string {
	s, _ = p.masker.Text(s)
	return s
}

// Names is the other half: hosts, fields, names and words.
func (p *Pseudonyms) Names(s string) string {
	if p.hosts {
		s = p.hideHosts(s)
	}
	for _, re := range p.fields {
		s = re.ReplaceAllStringFunc(s, func(x string) string {
			m := re.FindStringSubmatch(x)
			v := strings.TrimSpace(m[2])
			if v == "" || strings.Contains(v, Dots) || reStandIn.FindString(v) == v {
				return x
			}
			return m[1] + strings.Replace(m[2], v, p.Token(KindValue, v), 1) + m[3]
		})
	}
	if len(p.names) > 0 {
		s = outside(s, p.hideNames)
	}
	if p.words != nil {
		s = outside(s, func(x string) string {
			return p.words.ReplaceAllStringFunc(x, func(w string) string { return p.Token(KindName, w) })
		})
	}
	return s
}

// Restore puts the values back. Unknown stand-ins stay, see Unknown.
func (p *Pseudonyms) Restore(s string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	for range 4 { // the value of a field can hold stand-ins itself
		if !strings.Contains(s, "_") || !reStandIn.MatchString(s) {
			break
		}
		next := reStandIn.ReplaceAllStringFunc(s, func(t string) string {
			if v, ok := p.values[t]; ok {
				return v
			}
			return t
		})
		if next == s {
			break
		}
		s = next
	}
	return s
}

// Unknown lists the stand-ins in s that stand for nothing known, such as
// ones a model made up.
func (p *Pseudonyms) Unknown(s string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, t := range reStandIn.FindAllString(s, -1) {
		if _, ok := p.values[t]; !ok && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// State is what NewPseudonyms needs to go on later.
func (p *Pseudonyms) State() ([]Entry, map[string]int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]Entry, 0, len(p.values))
	for _, t := range slices.Sorted(maps.Keys(p.values)) {
		out = append(out, Entry{t, p.values[t]})
	}
	return out, maps.Clone(p.counters)
}

// outside runs f on what lies between stand-ins.
func outside(s string, f func(string) string) string {
	var b strings.Builder
	last := 0
	for _, l := range reStandIn.FindAllStringIndex(s, -1) {
		b.WriteString(f(s[last:l[0]]))
		b.WriteString(s[l[0]:l[1]])
		last = l[1]
	}
	b.WriteString(f(s[last:]))
	return b.String()
}

func wordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

func firstWord(s string) string {
	if i := strings.IndexFunc(s, func(r rune) bool { return !wordRune(r) }); i >= 0 {
		return s[:i]
	}
	return s
}

// hideNames replaces known names that stand as whole words, the longest
// that fits.
func (p *Pseudonyms) hideNames(s string) string {
	var b strings.Builder
	last := 0
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if !wordRune(r) {
			i += n
			continue
		}
		w := firstWord(s[i:])
		found := false
		for _, c := range p.names[w] {
			if !strings.HasPrefix(s[i:], c.text) {
				continue
			}
			end := i + len(c.text)
			before, _ := utf8.DecodeLastRuneInString(c.text)
			if after, _ := utf8.DecodeRuneInString(s[end:]); end < len(s) && wordRune(before) && wordRune(after) {
				continue
			}
			b.WriteString(s[last:i])
			b.WriteString(p.Token(c.kind, c.text))
			i, last, found = end, end, true
			break
		}
		if !found {
			i += len(w)
		}
	}
	b.WriteString(s[last:])
	return b.String()
}

// --- hosts -------------------------------------------------------------

var (
	reURLHost = regexp.MustCompile(`(?i)(\b(?:https?|s?ftps?|ssh|wss?|amqps?|mqtts?|ldaps?|smtps?|imaps?|pop3s?|tcp|ssl|jdbc:[a-z0-9:]+|rfc)://(?:[^\s/@"'<>]*@)?)([a-z0-9](?:[a-z0-9._-]*[a-z0-9])?)`)
	// a name without an address around it; only known endings, as code is
	// full of names with dots
	reBareHost = regexp.MustCompile(`(?i)(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+(?:com|net|org|eu|de|at|ch|uk|fr|nl|be|dk|se|no|fi|pl|cz|pt|it|es|us|ca|au|in|jp|cn|br|io|ai|cloud|online|info|biz|local|lan|corp|intern|internal)\b`)
	reIPv4     = regexp.MustCompile(`\b(?:(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\.){3}(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\b`)
)

// publicHosts are in namespaces and documentation links; what is under the
// first list is public, too.
var (
	publicDomains = []string{"w3.org", "xmlsoap.org", "oasis-open.org", "omg.org", "apache.org", "sun.com", "java.net", "oracle.com",
		"springframework.org", "groovy-lang.org", "ietf.org", "iso.org", "unece.org", "microsoft.com", "json-schema.org", "saxonica.com", "exslt.org"}
	publicHosts = []string{"sap.com", "www.sap.com", "help.sap.com", "api.sap.com", "localhost", "127.0.0.1", "0.0.0.0"}
	// a dotted name that starts like this is a package of code
	codeStarts = []string{"com", "org", "net", "java", "javax", "jakarta", "groovy", "groovyx", "sap", "message", "it"}
	// endings that are also names in code need two dots
	codeEndings = []string{"it", "io", "in", "is", "no", "be", "at", "info", "online", "internal", "ai"}
)

func (p *Pseudonyms) keepsHost(h string) bool {
	h = strings.ToLower(h)
	if slices.Contains(publicHosts, h) || slices.ContainsFunc(publicDomains, func(d string) bool { return h == d || strings.HasSuffix(h, "."+d) }) {
		return true
	}
	return p.own != "" && (h == p.own || sapHost(h) && ownLabel(h) == ownLabel(p.own)) || strings.HasPrefix(h, "this-tenant")
}

func sapHost(h string) bool {
	return strings.HasSuffix(h, ".ondemand.com") || strings.HasSuffix(h, ".sapcloud.cn")
}

// ownLabel is the tenant in the name of one of its hosts: l1234-tmn and
// l1234-iflmap are one tenant.
func ownLabel(h string) string {
	l, _, _ := strings.Cut(h, ".")
	return strings.TrimSuffix(strings.TrimSuffix(l, "-tmn"), "-iflmap")
}

func (p *Pseudonyms) hideHosts(s string) string {
	s = reURLHost.ReplaceAllStringFunc(s, func(x string) string {
		m := reURLHost.FindStringSubmatch(x)
		if p.keepsHost(m[2]) {
			return x
		}
		return m[1] + p.Token(KindHost, m[2])
	})
	bare := func(re *regexp.Regexp, ok func(h string) bool) {
		s = outside(s, func(x string) string {
			var b strings.Builder
			last := 0
			for _, l := range re.FindAllStringIndex(x, -1) {
				if l[0] > 0 && strings.ContainsRune("._-@$/\\", rune(x[l[0]-1])) && !(x[l[0]-1] == '/' && l[0] > 1 && x[l[0]-2] == '/') {
					continue
				}
				if rest := x[l[1]:]; rest != "" && (strings.ContainsRune("_-(@", rune(rest[0])) || rest[0] == '.' && len(rest) > 1 && wordRune(rune(rest[1])) || strings.HasPrefix(rest, ".*")) {
					continue
				}
				if h := x[l[0]:l[1]]; ok(h) && !p.keepsHost(h) {
					b.WriteString(x[last:l[0]])
					b.WriteString(p.Token(KindHost, h))
					last = l[1]
				}
			}
			b.WriteString(x[last:])
			return b.String()
		})
	}
	bare(reBareHost, func(h string) bool {
		labels := strings.Split(strings.ToLower(h), ".")
		if slices.Contains(codeStarts, labels[0]) {
			return false
		}
		return len(labels) > 2 || !slices.Contains(codeEndings, labels[len(labels)-1])
	})
	bare(reIPv4, func(string) bool { return true })
	return s
}
