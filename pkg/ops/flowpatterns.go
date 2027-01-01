package ops

import (
	"cmp"
	"errors"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/cpars-innovation/cpicli/internal/output"
	"github.com/cpars-innovation/cpicli/pkg/iflow"
)

// FlowPattern is a group of flows that are built alike: started by the same
// kind of adapter and calling the same kinds of systems.
type FlowPattern struct {
	Senders   []string `json:"senders"`
	Receivers []string `json:"receivers"`
	// Typical is the flow whose steps are nearest to those of the others.
	Typical string   `json:"typical"`
	Flows   []string `json:"flows"`
}

// FlowPatterns groups flows by what they connect, the largest group first. A
// flow that stands alone is no pattern.
func FlowPatterns(flows []IFlowFacts) []FlowPattern {
	groups := map[string][]IFlowFacts{}
	kinds := func(list []Trigger) []string {
		out := []string{}
		for _, t := range list {
			if t.Adapter != "" && !slices.Contains(out, t.Adapter) {
				out = append(out, t.Adapter)
			}
		}
		slices.Sort(out)
		return out
	}
	for _, f := range flows {
		in, to := kinds(f.Triggers), kinds(f.Receivers)
		if len(in)+len(to) > 0 {
			k := strings.Join(in, "+") + " > " + strings.Join(to, "+")
			groups[k] = append(groups[k], f)
		}
	}
	out := []FlowPattern{}
	for _, k := range slices.Sorted(maps.Keys(groups)) {
		g := groups[k]
		if len(g) < 2 {
			continue
		}
		slices.SortFunc(g, func(a, b IFlowFacts) int { return cmp.Compare(a.ID, b.ID) })
		p := FlowPattern{Senders: kinds(g[0].Triggers), Receivers: kinds(g[0].Receivers)}
		// the distance to all others from counts per kind of step, as a median:
		// hundreds of flows need no comparison of every pair
		middle := map[string]int{}
		for _, f := range g {
			for s := range f.Steps {
				middle[s] = 0
			}
		}
		for s := range middle {
			var n []int
			for _, f := range g {
				n = append(n, f.Steps[s])
			}
			slices.Sort(n)
			middle[s] = n[(len(n)-1)/2]
		}
		best := -1
		for _, f := range g {
			p.Flows = append(p.Flows, f.ID)
			away := 0
			for s, n := range middle {
				away += max(n-f.Steps[s], f.Steps[s]-n)
			}
			if best < 0 || away < best {
				best, p.Typical = away, f.ID
			}
		}
		out = append(out, p)
	}
	slices.SortStableFunc(out, func(a, b FlowPattern) int { return len(b.Flows) - len(a.Flows) })
	return out
}

// reOwnSetting are adapter settings that belong to one system or customer.
var reOwnSetting = regexp.MustCompile(`(?i)(credential|alias|user|password|host|url|uri|address|directory|^path$|queue|email|^to$|^from$|^cc$|^bcc$|subject|partner|client|location|certificate|token|scope|resource|account|role)`)

// keptSetting are values of such settings that only choose a behaviour.
var keptSetting = regexp.MustCompile(`^(?i:|\*|true|false|none|\d+|[a-z]+based|ESBMessaging\.send|\$\{[^}]*\})$`)

// TemplateFromIFlow takes what belongs to one customer out of the files of a
// flow: addresses, credentials and the like in its adapters and the values of
// its parameters. Scripts, mappings and the values content modifiers set stay:
// they are what a template is for, and must be looked at. address is the new
// address of its senders. It returns what was replaced, in words.
func TemplateFromIFlow(files map[string][]byte, address string) ([]string, error) {
	var notes []string
	found := false
	for _, p := range slices.Sorted(maps.Keys(files)) {
		switch {
		case strings.HasSuffix(p, ".iflw"):
			found = true
			doc := iflow.NewDocument()
			if err := doc.ReadFromBytes(files[p]); err != nil {
				return nil, err
			}
			for _, a := range doc.FindElements("//messageFlow") {
				var sender bool
				for _, pr := range a.FindElements("extensionElements/property") {
					if k, v := pr.SelectElement("key"), pr.SelectElement("value"); k != nil && v != nil && k.Text() == "direction" {
						sender = v.Text() == "Sender"
					}
				}
				for _, pr := range a.FindElements("extensionElements/property") {
					k, v := pr.SelectElement("key"), pr.SelectElement("value")
					if k == nil || v == nil || !reOwnSetting.MatchString(k.Text()) || keptSetting.MatchString(strings.TrimSpace(v.Text())) || reParameterRef.MatchString(v.Text()) || k.Text() == "cmdVariantUri" {
						continue
					}
					value := "TEMPLATE"
					switch {
					case sender && slices.Contains(addressKeys, k.Text()):
						value = address
					case strings.Contains(v.Text(), "://"):
						value = "https://template.example.com"
					case strings.HasPrefix(v.Text(), "/"):
						value = "/template"
					}
					notes = append(notes, a.SelectAttrValue("name", "")+": "+k.Text())
					v.SetText(value)
				}
			}
			text, err := doc.WriteToBytes()
			if err != nil {
				return nil, err
			}
			files[p] = text
		case strings.HasSuffix(p, "/parameters.prop"):
			empty := map[string]string{}
			for k, v := range PropertyValues(files[p]) {
				if !keptSetting.MatchString(strings.TrimSpace(v)) {
					empty[k] = "TEMPLATE"
					notes = append(notes, "parameter "+k)
				}
			}
			files[p] = setProperties(files[p], empty, true)
		}
	}
	if !found {
		return nil, output.Usage(errors.New("the flow has no model"))
	}
	slices.Sort(notes)
	return notes, nil
}

var reScriptAddress = regexp.MustCompile(`(?i)https?://([a-z0-9.-]+\.[a-z]{2,})`)

// ScriptAddresses lists the hosts that stand in the scripts of a flow, as
// "check.groovy: erp.example.com": TemplateFromIFlow leaves scripts as they are.
func ScriptAddresses(files map[string][]byte) []string {
	out := []string{}
	for _, p := range slices.Sorted(maps.Keys(files)) {
		if !strings.Contains(p, "/script/") {
			continue
		}
		for _, m := range reScriptAddress.FindAllSubmatch(files[p], -1) {
			host := strings.ToLower(string(m[1]))
			if line := path.Base(p) + ": " + host; !strings.HasSuffix(host, "w3.org") && !slices.Contains(out, line) {
				out = append(out, line)
			}
		}
	}
	return out
}
