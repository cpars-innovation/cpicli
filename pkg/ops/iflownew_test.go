package ops

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cpars-innovation/cpicli/pkg/iflow"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func demoFlow(t *testing.T) func(string) (map[string][]byte, error) {
	return func(flow string) (map[string][]byte, error) {
		dirs, _ := filepath.Glob(filepath.Join("..", "..", "internal", "cpitest", "landscapes", "demo", "packages", "*", flow))
		require.Len(t, dirs, 1)
		files := map[string][]byte{}
		err := filepath.WalkDir(dirs[0], func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(dirs[0], p)
			files[filepath.ToSlash(rel)], err = os.ReadFile(p)
			return err
		})
		return files, err
	}
}

const everyBlock = `{"id":"Orders_New","name":"Orders & more","description":"Größe",
"allowedHeaders":["OrderId","X-*"],
"start":{"type":"https","system":"Shop","settings":{"urlPath":"/orders/new"}},
"steps":[
 {"name":"Keep","type":"content-modifier","headers":[{"name":"id","type":"xpath","value":"/Order/@id"}],"properties":[{"name":"p","type":"constant","value":"a < b"}]},
 {"name":"Check","type":"script","file":"check.groovy"},
 {"name":"Which?","type":"router","routes":[
   {"name":"big","condition":"${property.p} = 'x'","steps":[{"name":"Map","type":"xslt","file":"map.xsl"},{"name":"Inner","type":"router","routes":[{"name":"a","xpath":true,"condition":"/a"},{"name":"b"}]}]},
   {"name":"else"}]},
 {"name":"JSON","type":"xml-to-json"},
 {"name":"Ask","type":"request-reply","receiver":{"type":"http","system":"ERP","settings":{"httpAddressWithoutQuery":"{{ERP_URL}}/x","credentialName":"ERP_User","authenticationMethod":"Basic"}}},
 {"name":"Tell","type":"request-reply","receiver":{"type":"processdirect","settings":{"address":"/log"}}}],
"onError":[{"name":"Answer","type":"content-modifier","body":"failed: ${exception.message}"}],"failAfterError":true,
"files":[{"name":"check.groovy","text":"def x = 1"},{"name":"map.xsl","text":"<x/>"}],
"parameters":{"ERP_URL":"https://erp.example.com"}}`

func newSpec(t *testing.T, text string) NewIFlowSpec {
	t.Helper()
	var s NewIFlowSpec
	require.NoError(t, json.Unmarshal([]byte(text), &s))
	return s
}

func TestNewIFlow(t *testing.T) {
	files, err := NewIFlow(newSpec(t, everyBlock), nil)
	require.NoError(t, err)
	model := files["src/main/resources/scenarioflows/integrationflow/Orders_New.iflw"]
	m, err := iflow.Parse(model)
	require.NoError(t, err)
	assert.Empty(t, m.Unreachable())
	assert.Empty(t, m.MissingRefs, "SAP's runtime needs the references")
	assert.Empty(t, iflow.ScriptStepGaps(m))
	wrong, err := iflow.CheckLayout(model)
	require.NoError(t, err)
	assert.Empty(t, wrong)
	line, err := iflow.Line(model)
	require.NoError(t, err)
	require.Len(t, line, 2)
	assert.Equal(t, "exception", line[1].Kind)
	var names []string
	for _, s := range line[0].Steps {
		names = append(names, s.Name)
	}
	assert.Equal(t, []string{"Start", "Keep", "Check", "Which?", "JSON", "Ask", "Tell", "End"}, names)

	dir := t.TempDir()
	for p, data := range files {
		writeFlow(t, dir, map[string]string{p: string(data)})
	}
	f, err := AnalyzeIFlow(os.DirFS(dir))
	require.NoError(t, err)
	assert.Equal(t, "Orders & more", f.Name)
	assert.Equal(t, []Trigger{{Adapter: "HTTPS", Address: "/orders/new"}}, f.Triggers)
	assert.Equal(t, []string{"ERP_URL"}, f.Parameters)
	assert.Equal(t, "https://erp.example.com", PropertyValues(files["src/main/resources/parameters.prop"])["ERP_URL"])
	assert.Contains(t, string(files["metainfo.prop"]), `Gr\u00f6\u00dfe`)
	// the copy of a new flow works as that of any other
	_, err = CopyIFlow(nil, IFlowCopyOptions{FromDir: dir, TargetDir: filepath.Join(t.TempDir(), "x"), ID: "Copy", Addresses: []string{"/copy"}})
	require.NoError(t, err)
}

func TestNewIFlowBorrows(t *testing.T) {
	spec := newSpec(t, `{"id":"N","start":{"like":{"flow":"Orders_IDoc_In","step":"MessageFlow_Sender"},"settings":{"address":"/n"}},
"steps":[{"name":"J","like":{"flow":"Orders_IDoc_In","step":"IDoc to JSON"}},{"name":"Call","type":"request-reply","receiver":{"like":{"flow":"Orders_Route","step":"MessageFlow_R0"}}}]}`)
	files, err := NewIFlow(spec, demoFlow(t))
	require.NoError(t, err)
	model := string(files["src/main/resources/scenarioflows/integrationflow/N.iflw"])
	assert.Contains(t, model, "cname::sap:IDOC")
	assert.Contains(t, model, "<value>ERP_User</value>")
	assert.NotContains(t, model, "/orders/idoc")
	assert.NotEmpty(t, PropertyValues(files["src/main/resources/parameters.prop"])["ERP_URL"], "the value of a borrowed parameter comes along")

	// the script of a borrowed step comes along
	src, err := demoFlow(t)("Orders_In")
	require.NoError(t, err)
	m, err := iflow.Parse(src["src/main/resources/scenarioflows/integrationflow/Orders_In.iflw"])
	require.NoError(t, err)
	for _, e := range m.Elements {
		if e.Props["script"] == "" {
			continue
		}
		files, err := NewIFlow(NewIFlowSpec{ID: "S", FlowSpec: iflow.FlowSpec{Start: iflow.AdapterSpec{Type: "timer", Settings: map[string]string{"daily": "06:05"}},
			Steps: []iflow.StepSpec{{Name: "x", Like: &iflow.Borrowed{Flow: "Orders_In", Step: e.ID}}}}}, demoFlow(t))
		require.NoError(t, err)
		assert.Equal(t, src["src/main/resources/script/"+e.Props["script"]], files["src/main/resources/script/"+e.Props["script"]])
		assert.Contains(t, string(files["src/main/resources/scenarioflows/integrationflow/S.iflw"]), "0+5+6+?+*+*+*")
	}
}

func TestNewIFlowRefuses(t *testing.T) {
	for change, want := range map[string]string{
		`"type":"https","system":"Shop"=>"type":"sftp"`:                     `unknown start "sftp"`,
		`"urlPath":"/orders/new"=>"path":"/x"`:                              "needs the setting urlPath",
		`"file":"check.groovy"=>"file":"../check.groovy"`:                   "is not a script",
		`"name":"JSON","type":"xml-to-json"=>"name":"JSON","type":"filter"`: `unknown type "filter"`,
		`"name":"JSON"=>"name":"Check"`:                                     "needs a name of its own",
		`{"name":"else"}=>{"name":"else","condition":"1 = 1"}`:              "no default route",
		`,"parameters":{=>,"x":{`:                                           "has no value",
		`{"name":"map.xsl","text":"<x/>"}=>{"name":"y.xsl","text":"<x/>"}`:  "a step uses map.xsl",
		`"credentialName":"ERP_User"=>"password":"x"`:                       `no setting "password"`,
		`"name":"Tell","type":"request-reply"=>"name":"Tell","type":"send"`: "no Send over ProcessDirect",
		`"type":"https","system":"Shop","settings":{"urlPath":"/orders/new"}=>"type":"timer","settings":{"daily":"06:00","once":"true"}`: "needs the setting daily",
		`"id":"Orders_New"=>"id":"a/b"`:                                "invalid flow ID",
		`"name":"Check","type":"script"=>"name":"Check","type":"send"`: "file: only for script and xslt",
	} {
		old, repl, _ := strings.Cut(change, "=>")
		text := strings.ReplaceAll(everyBlock, "\n\"parameters\"", "\"parameters\"")
		require.Contains(t, text, old)
		_, err := NewIFlow(newSpec(t, strings.Replace(text, old, repl, 1)), nil)
		assert.ErrorContains(t, err, want, change)
	}
}

func TestNewIFlowStylesheetFromAHeader(t *testing.T) {
	files, err := NewIFlow(newSpec(t, `{"id":"Map_It","start":{"type":"processdirect","settings":{"address":"/m"}},"steps":[{"name":"Map","type":"xslt","header":"Sheet"}]}`), nil)
	require.NoError(t, err)
	m, err := iflow.Parse(files["src/main/resources/scenarioflows/integrationflow/Map_It.iflw"])
	require.NoError(t, err)
	for _, e := range m.Elements {
		if e.Name == "Map" {
			assert.Equal(t, []string{"mappingSrcHeader", "Sheet"}, []string{e.Props["mappingSource"], e.Props["mappingHeaderNameKey"]})
			assert.NotContains(t, e.Props, "mappinguri")
		}
	}
}

func TestNewIFlowScriptVersion2(t *testing.T) {
	spec := func(name, text string) string {
		return `{"id":"Mark_It","start":{"type":"processdirect","settings":{"address":"/m"}},"steps":[{"name":"Mark","type":"script","file":"` + name + `"}],"files":[{"name":"` + name + `","text":"` + text + `"}]}`
	}
	v2, v1 := "import com.sap.it.script.v2.api.Message", "import com.sap.gateway.ip.core.customdev.util.Message"
	files, err := NewIFlow(newSpec(t, spec("v2/mark.groovy", v2)), nil)
	require.NoError(t, err)
	assert.Equal(t, v2, string(files["src/main/resources/script/v2/mark.groovy"]))
	m, err := iflow.Parse(files["src/main/resources/scenarioflows/integrationflow/Mark_It.iflw"])
	require.NoError(t, err)
	for _, e := range m.Elements {
		if e.Name == "Mark" {
			assert.Equal(t, []string{"2.0", "v2/mark.groovy"}, []string{e.Props["componentVersion"], e.Props["script"]})
			assert.Contains(t, e.Props["cmdVariantUri"], "GroovyScript/version::2.0.0")
		}
	}
	_, err = NewIFlow(newSpec(t, spec("mark.groovy", v2)), nil)
	require.ErrorContains(t, err, "name it v2/mark.groovy")
	_, err = NewIFlow(newSpec(t, spec("v2/mark.groovy", v1)), nil)
	require.ErrorContains(t, err, "API of version 1")
	for _, name := range []string{"v2/../mark.groovy", "v2/mark.js", "v3/mark.groovy"} {
		_, err = NewIFlow(newSpec(t, spec(name, v2)), nil)
		require.ErrorContains(t, err, "is not a script", name)
	}
}

func TestPropertyValuesEscapes(t *testing.T) {
	for _, v := range []string{"Größe € 😀", "#1 = a:b!", `C:\temp\new`, " both ", "a\tb\nc", ""} {
		assert.Equal(t, v, PropertyValues(setProperties(nil, map[string]string{"A b": v}, true))["A b"], "%q", v)
	}
	assert.Equal(t, map[string]string{"a": "#x!", "b": "é"}, PropertyValues([]byte("a=\\#x\\!\r\nb = \\u00E9\n")))
}

func TestNewIFlowWithATimer(t *testing.T) {
	for settings, want := range map[string]string{`{"daily":"06:05"}`: "0+5+6+?", `{"once":"true"}`: "fireNow=true"} {
		files, err := NewIFlow(newSpec(t, `{"id":"T","start":{"type":"timer","settings":`+settings+`},"steps":[{"name":"x","type":"content-modifier","body":"a"}]}`), nil)
		require.NoError(t, err)
		assert.Contains(t, string(files["src/main/resources/scenarioflows/integrationflow/T.iflw"]), want)
		dir := t.TempDir()
		for p, data := range files {
			writeFlow(t, dir, map[string]string{p: string(data)})
		}
		f, err := AnalyzeIFlow(os.DirFS(dir))
		require.NoError(t, err)
		assert.Equal(t, []Trigger{{Adapter: "Timer"}}, f.Triggers, "it starts by itself")
	}
}
