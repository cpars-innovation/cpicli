package iflow

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

// The kinds of a Use.
const (
	UseCredential  = "credential" // user credentials, OAuth clients, secure parameters
	UseKey         = "key"        // an alias in the keystore
	UseJDBC        = "jdbc"       // a JDBC data source
	UseDataStore   = "data_store"
	UseVariable    = "variable"
	UseNumberRange = "number_range"
	UseQueue       = "queue"
	UseCollection  = "script_collection"
	UseMapping     = "message_mapping" // a message mapping artifact
	UsePD          = "pd"              // a Partner Directory parameter, PID:ID
)

// Use is something outside the flow that it needs by name.
type Use struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Parameter is the externalised parameter the name comes from.
	Parameter string `json:"parameter,omitempty"`
	// AtRuntime: the name is an expression or a parameter without a value, so
	// it is not known here.
	AtRuntime bool `json:"atRuntime,omitempty"`
	// Entry is the parameter ID of a Partner Directory use, also when only the
	// partner ID is decided at runtime.
	Entry string `json:"entry,omitempty"`
	// Where are the steps, adapters and scripts that use it.
	Where []string `json:"where"`
}

var (
	credentialKey = regexp.MustCompile(`(?i)credential_?(name)?$`)
	aliasKey      = regexp.MustCompile(`(?i)alias$`)
	parameterRef  = regexp.MustCompile(`\{\{([^{}]+)\}\}`)
	tableRow      = regexp.MustCompile(`(?s)<row>.*?</row>`)
	tableCell     = regexp.MustCompile(`(?s)<cell(?: id=['"]([^'"]+)['"])?(?:/>|>(.*?)</cell>)`)
	// names a script gives as plain text
	scriptCredential = regexp.MustCompile(`\.getUserCredential\s*\(\s*["']([^"'$\n]+)["']`)
	scriptKey        = regexp.MustCompile(`\.(?:getKey|getKeyPair|getCertificate)\s*\(\s*["']([^"'$\n]+)["']`)
	scriptNumber     = regexp.MustCompile(`\.getNextValuefromNumberRange\s*\(\s*["']([^"'$\n]+)["']`)
	cellText         = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'", "&amp;", "&")
)

// Uses lists what a flow refers to by name outside itself, sorted by kind and
// name. params are the values of its parameters, scripts its own scripts by
// name. A name a script builds is not found.
func Uses(data []byte, params, scripts map[string]string) ([]Use, error) {
	m, err := Parse(data)
	if err != nil {
		return nil, err
	}
	found := map[[2]string]*Use{}
	resolve := func(u *Use, text string) string {
		return strings.TrimSpace(parameterRef.ReplaceAllStringFunc(text, func(ref string) string {
			key := strings.TrimSpace(ref[2 : len(ref)-2])
			u.Parameter = key
			return cmp.Or(params[key], ref)
		}))
	}
	put := func(u Use, where string) {
		if u.Name == "" {
			return
		}
		u.AtRuntime = u.AtRuntime || isExpression(u.Name)
		k := [2]string{u.Kind, u.Name}
		if found[k] == nil {
			found[k] = &u
		}
		if f := found[k]; !slices.Contains(f.Where, where) {
			f.Where = append(f.Where, where)
		}
	}
	add := func(kind, name, where string) {
		u := Use{Kind: kind}
		u.Name = resolve(&u, name)
		put(u, where)
	}
	addPD := func(text, where string) {
		u := Use{Kind: UsePD}
		for _, r := range PDRefs(resolve(&u, text)) {
			p := Use{Kind: UsePD, Name: r.Pid + ":" + r.ID, Parameter: u.Parameter, AtRuntime: r.Dynamic()}
			if !r.DynamicID() {
				p.Entry = r.ID
			}
			put(p, where)
		}
	}
	all := slices.Clone(m.Adapters)
	for _, id := range m.Order {
		all = append(all, m.Elements[id])
	}
	for _, e := range all {
		where := label(e)
		if t := e.Props["ComponentType"]; t != "" && e.Tag == "messageFlow" {
			where = t
			if e.Name != "" && e.Name != t {
				where = e.Name + " (" + t + ")"
			}
		}
		jdbc := strings.EqualFold(e.Props["ComponentType"], "JDBC")
		for k, v := range e.Props {
			if strings.Contains(v, "pd:") {
				addPD(v, where)
			}
			switch {
			case credentialKey.MatchString(k):
				add(UseCredential, v, where)
			case aliasKey.MatchString(k) && jdbc:
				add(UseJDBC, v, where)
			case aliasKey.MatchString(k):
				add(UseKey, v, where)
			case strings.HasPrefix(k, "QueueName"):
				add(UseQueue, v, where)
			case k == "storageName":
				add(UseDataStore, v, where)
			case k == "scriptBundleId":
				add(UseCollection, v, where)
			case k == "mappingpath":
				if ref, ok := strings.CutPrefix(v, "p://"); ok {
					add(UseMapping, ref[strings.LastIndex(ref, "/")+1:], where)
				}
			case k == "variable" || k == "headerTable" || k == "propertyTable":
				for _, row := range tableRow.FindAllString(v, -1) {
					cell := map[string]string{}
					for i, c := range tableCell.FindAllStringSubmatch(row, -1) {
						if c[1] == "" && i == 0 {
							c[1] = "Name" // Write Variables: no ids, the name first
						}
						cell[c[1]] = cellText.Replace(c[2])
					}
					t := strings.ToLower(strings.ReplaceAll(cell["Type"], " ", ""))
					switch {
					case k == "variable":
						add(UseVariable, cell["Name"], where)
					case t == "nrc" || t == "numberrange":
						add(UseNumberRange, cell["Value"], where)
					case strings.HasSuffix(t, "variable") || t == "local_var" || t == "global_var":
						add(UseVariable, cell["Value"], where)
					}
				}
			}
		}
	}
	for name, text := range scripts {
		for _, r := range PDRefs(text) {
			p := Use{Kind: UsePD, Name: r.Pid + ":" + r.ID, AtRuntime: r.Dynamic()}
			if !r.DynamicID() {
				p.Entry = r.ID
			}
			put(p, name)
		}
		for _, s := range []struct {
			kind, needs string
			re          *regexp.Regexp
		}{{UseCredential, "", scriptCredential}, {UseKey, "KeystoreService", scriptKey}, {UseNumberRange, "", scriptNumber}} {
			if !strings.Contains(text, s.needs) {
				continue
			}
			for _, f := range s.re.FindAllStringSubmatch(text, -1) {
				add(s.kind, f[1], name)
			}
		}
	}
	out := make([]Use, 0, len(found))
	for _, u := range found {
		slices.Sort(u.Where)
		out = append(out, *u)
	}
	slices.SortFunc(out, func(a, b Use) int { return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name)) })
	return out, nil
}
