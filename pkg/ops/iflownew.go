package ops

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/cpars-innovation/cpicli/internal/output"
	"github.com/cpars-innovation/cpicli/pkg/iflow"
)

// NewIFlowSpec describes a new integration flow with its files.
type NewIFlowSpec struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	iflow.FlowSpec
	// Files are the scripts and stylesheets the steps name.
	Files []NewFile `json:"files,omitempty"`
	// Parameters are the values of the {{parameters}} in the settings.
	Parameters map[string]string `json:"parameters,omitempty"`
}

// NewFile is a file of a new flow.
type NewFile struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// NewIFlow builds the files of a new flow, path -> content, from its
// description. source gives the files of a flow a step is borrowed from.
// Nothing is written anywhere.
func NewIFlow(spec NewIFlowSpec, source func(flow string) (map[string][]byte, error)) (map[string][]byte, error) {
	if !reArtifactID.MatchString(spec.ID) {
		return nil, output.Usagef("invalid flow ID %q: letters, digits, '_', '.', '-', at most 100 characters", spec.ID)
	}
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		name = spec.ID
	}
	if strings.ContainsAny(name, "\r\n") {
		return nil, output.Usagef("the name must be a single line")
	}
	from := map[string]map[string][]byte{}
	load := func(flow string) (map[string][]byte, error) {
		if from[flow] == nil {
			if source == nil {
				return nil, errors.New("there are no flows to borrow from")
			}
			files, err := source(flow)
			if err != nil {
				return nil, err
			}
			from[flow] = files
		}
		return from[flow], nil
	}
	built, err := iflow.Build(spec.FlowSpec, func(flow string) ([]byte, error) {
		files, err := load(flow)
		if err != nil {
			return nil, err
		}
		for _, p := range slices.Sorted(maps.Keys(files)) {
			if strings.HasSuffix(p, ".iflw") {
				return files[p], nil
			}
		}
		return nil, fmt.Errorf("%s has no flow model", flow)
	})
	if err != nil {
		return nil, output.Usage(err)
	}
	out := map[string][]byte{
		"META-INF/MANIFEST.MF": setManifestHeaders([]byte("Manifest-Version: 1.0\r\nBundle-ManifestVersion: 2\r\nBundle-Name: x\r\nBundle-SymbolicName: x\r\nBundle-Version: 1.0.0\r\nSAP-BundleType: IntegrationFlow\r\nSAP-NodeType: IFLMAP\r\nSAP-RuntimeProfile: iflmap\r\n\r\n"),
			map[string]string{"Bundle-Name": name, "Bundle-SymbolicName": spec.ID + "; singleton:=true"}),
		"metainfo.prop": setProperties(nil, map[string]string{"description": spec.Description}, false),
		ResourcesDir + "/scenarioflows/integrationflow/" + spec.ID + ".iflw": built.Model,
	}
	// the files of its own steps
	given := map[string]string{}
	for _, f := range spec.Files {
		if _, twice := given[f.Name]; twice {
			return nil, output.Usagef("file %s is given twice", f.Name)
		}
		given[f.Name] = f.Text
	}
	used := map[string]bool{}
	for _, p := range built.Files {
		_, base, _ := strings.Cut(p, "/") // below script/ or mapping/
		text, ok := given[base]
		if !ok || strings.TrimSpace(text) == "" {
			return nil, output.Usagef("a step uses %s: give its content in files", base)
		}
		used[base] = true
		if strings.HasPrefix(p, "script/") && strings.HasSuffix(p, ".groovy") {
			v2 := strings.HasPrefix(base, "v2/")
			if !v2 && reScriptV2.MatchString(text) {
				return nil, output.Usagef("%s is a script of version 2 (com.sap.it.script.v2.api): name it v2/%s, in the step and in files", base, base)
			}
			if v2 && strings.Contains(text, "com.sap.gateway.ip.core.customdev.util") {
				return nil, output.Usagef("%s uses the API of version 1: name it %s, in the step and in files, or use com.sap.it.script.v2.api", base, strings.TrimPrefix(base, "v2/"))
			}
		}
		out[ResourcesDir+"/"+p] = []byte(text)
	}
	for _, f := range spec.Files {
		if !used[f.Name] {
			return nil, output.Usagef("no step uses the file %s", f.Name)
		}
	}
	for _, flow := range slices.Sorted(maps.Keys(built.Borrowed)) {
		for _, p := range built.Borrowed[flow] {
			data, ok := from[flow][ResourcesDir+"/"+p]
			if !ok {
				return nil, output.Usagef("%s, which a borrowed step uses, is not in %s", p, flow)
			}
			if old, ok := out[ResourcesDir+"/"+p]; ok && string(old) != string(data) {
				return nil, output.Usagef("two different files named %s: give the script of one step another name", p)
			}
			out[ResourcesDir+"/"+p] = data
		}
	}
	return out, newParameters(out, built.Parameters, spec.Parameters, from)
}

// reScriptV2 finds a script written for a Groovy step of version 2.
var reScriptV2 = regexp.MustCompile(`\bcom\.sap\.it\.script\.v2\b|(?m)^\s*package\s+script\.v2\b`)

// newParameters writes the values and definitions of the parameters in use.
func newParameters(out map[string][]byte, uses []iflow.ParameterUse, given map[string]string, from map[string]map[string][]byte) error {
	values, origin := map[string]string{}, map[string]string{}
	for _, u := range uses {
		v, ok := given[u.Name]
		if !ok && u.Flow != "" {
			v, ok = PropertyValues(from[u.Flow][ResourcesDir+"/parameters.prop"])[u.Name]
		}
		if !ok {
			return output.Usagef("the parameter {{%s}} (%s, %s) has no value: give it in parameters", u.Name, u.Owner, u.Key)
		}
		if old, twice := values[u.Name]; twice && old != v {
			return output.Usagef("the parameter {{%s}} has different values in %s and %s: give it in parameters", u.Name, origin[u.Name], u.Flow)
		}
		values[u.Name], origin[u.Name] = v, u.Flow
	}
	for _, k := range slices.Sorted(maps.Keys(given)) {
		if _, ok := values[k]; !ok {
			return output.Usagef("no setting uses the parameter {{%s}}", k)
		}
	}
	if len(values) == 0 {
		return nil
	}
	var def strings.Builder
	def.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="no"?><parameters>`)
	for _, k := range slices.Sorted(maps.Keys(values)) {
		// without <constraint/> the tenant cannot import the flow
		fmt.Fprintf(&def, "<parameter><key/><name>%s</name><type>xsd:string</type><isRequired>false</isRequired><constraint/><description/></parameter>", xmlEscape(k))
	}
	def.WriteString("<param_references>")
	for _, u := range uses {
		fmt.Fprintf(&def, `<reference attribute_category="%s" attribute_id="%s" attribute_uilabel="" param_key="%s"/>`, xmlEscape(u.Owner), xmlEscape(u.Variant+"/attrId::"+u.Key), xmlEscape(u.Name))
	}
	def.WriteString("</param_references></parameters>")
	out[ResourcesDir+"/parameters.propdef"] = []byte(def.String())
	out[ResourcesDir+"/parameters.prop"] = setProperties(nil, values, true)
	return nil
}
