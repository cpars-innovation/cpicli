package iflow

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testFlow builds a model: S -> steps in a row -> E in Process_1, plus more.
func testFlow(more, adapters string, steps ...string) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, `<bpmn2:definitions xmlns:bpmn2="b" xmlns:ifl="i"><bpmn2:collaboration id="C">%s</bpmn2:collaboration><bpmn2:process id="Process_1" name="Main"><bpmn2:startEvent id="S" name="Start"/>`, adapters)
	prev := "S"
	for i, s := range steps {
		id := fmt.Sprintf("T%d", i+1)
		kind, props, _ := strings.Cut(s, "|")
		fmt.Fprintf(&b, `<bpmn2:callActivity id="%s" name="Step %d"><bpmn2:extensionElements>%s`, id, i+1, prop("activityType", kind))
		if k, v, ok := strings.Cut(props, "="); ok {
			b.WriteString(prop(k, v))
		}
		fmt.Fprintf(&b, `</bpmn2:extensionElements></bpmn2:callActivity><bpmn2:sequenceFlow id="F%d" sourceRef="%s" targetRef="%s"/>`, i+1, prev, id)
		prev = id
	}
	fmt.Fprintf(&b, `<bpmn2:endEvent id="E"/><bpmn2:sequenceFlow id="F%d" sourceRef="%s" targetRef="E"/>%s</bpmn2:definitions>`, len(steps)+1, prev, strings.Replace(more, "<!--end-->", "</bpmn2:process>", 1))
	return []byte(b.String())
}

func prop(k, v string) string {
	return "<ifl:property><key>" + k + "</key><value>" + v + "</value></ifl:property>"
}

const end = "<!--end-->"

func TestTestSteps(t *testing.T) {
	data := testFlow(end, `<bpmn2:messageFlow id="M" sourceRef="T3" targetRef="R"><bpmn2:extensionElements>`+prop("ComponentType", "HTTP")+`</bpmn2:extensionElements></bpmn2:messageFlow>`,
		"Enricher", "Script|script=a.groovy", "ExternalCall", "Mapping", "DBstorage", "Filter")
	steps, err := TestSteps(data, map[string]string{"a.groovy": "message.setBody('x')"})
	require.NoError(t, err)
	require.Len(t, steps, 6)
	until := map[string][]string{}
	for _, s := range steps {
		until[s.ID] = s.Until
	}
	assert.Equal(t, map[string][]string{"T1": {"T1", "T2"}, "T2": {"T2"}, "T3": {}, "T4": {"T4"}, "T5": {}, "T6": {"T6"}}, until)
	assert.Equal(t, "connects to a system (HTTP)", steps[2].Blocked)
	assert.Contains(t, steps[4].Blocked, "DBstorage")

	p, err := NewTestPart(data, map[string]string{"a.groovy": ""}, "T1", "T2")
	require.NoError(t, err)
	assert.Equal(t, []string{"Process_1", "F1", "F3"}, []string{p.Process, p.StartFlow, p.EndFlow})
	require.Len(t, p.Steps, 2)
	assert.Equal(t, []string{"F2"}, p.Steps[0].Outgoing)
	for _, pair := range [][2]string{{"T1", "T4"}, {"T2", "T1"}, {"T3", "T3"}, {"T1", "x"}, {"S", "T1"}, {"T1", "E"}} {
		_, err := NewTestPart(data, map[string]string{"a.groovy": ""}, pair[0], pair[1])
		assert.Error(t, err, pair)
	}
}

func TestTestStepsScripts(t *testing.T) {
	why := func(scripts map[string]string, steps ...string) string {
		s, err := TestSteps(testFlow(end, "", steps...), scripts)
		require.NoError(t, err)
		return s[0].Blocked
	}
	for _, text := range []string{`new URL("https://x").text`, "def c = u.openConnection()", `"https://x".toURL().text`, "HttpClient.newHttpClient()", "service = ITApiFactory.getService(DataStoreService.class, null)",
		"camel.createProducerTemplate()", "new Socket(h, 1)", `"ls".execute()`, "evaluate(x)"} {
		assert.Contains(t, why(map[string]string{"a.groovy": text}, "Script|script=a.groovy"), "reaches outside", text)
	}
	assert.Empty(t, why(map[string]string{"a.groovy": `def ns = "https://sap.com/ns"; new XmlSlurper().parseText(b)`}, "Script|script=a.groovy"))
	assert.Contains(t, why(nil, "Script|script=a.groovy"), "was not read")
	assert.Contains(t, why(map[string]string{"udf.groovy": "new Socket()"}, "Mapping"), "udf.groovy")
	assert.Contains(t, why(nil, "Enricher|propertyTable=&lt;row>&lt;cell id='Type'>Number Range&lt;/cell>&lt;/row>"), "number range")
	assert.Contains(t, why(nil, "SomethingNew"), "SomethingNew")
}

func TestTestStepsProcesses(t *testing.T) {
	local := func(kind string) string {
		return end + `<bpmn2:process id="P2" name="Local"><bpmn2:startEvent id="S2"/><bpmn2:callActivity id="L" name="Inner"><bpmn2:extensionElements>` + prop("activityType", kind) + `</bpmn2:extensionElements></bpmn2:callActivity><bpmn2:sequenceFlow id="L1" sourceRef="S2" targetRef="L"/></bpmn2:process>`
	}
	s, err := TestSteps(testFlow(local("Filter"), "", "ProcessCallElement|processId=P2"), nil)
	require.NoError(t, err)
	assert.Empty(t, s[0].Blocked)
	s, err = TestSteps(testFlow(local("Send"), "", "ProcessCallElement|processId=P2"), nil)
	require.NoError(t, err)
	assert.Contains(t, s[0].Blocked, `calls "Local"`)

	// an error in the test may start the exception subprocess
	handler := `<bpmn2:subProcess id="X" triggeredByEvent="true"><bpmn2:startEvent id="XS"/><bpmn2:callActivity id="XT" name="Alert"><bpmn2:extensionElements>` + prop("activityType", "Send") + `</bpmn2:extensionElements></bpmn2:callActivity></bpmn2:subProcess>` + end
	data := testFlow(handler, "", "Filter")
	s, err = TestSteps(data, nil)
	require.NoError(t, err)
	assert.Contains(t, s[0].Blocked, "exception subprocess")
	assert.Empty(t, s[0].Until)
	_, err = NewTestPart(data, nil, "T1", "T1")
	assert.ErrorContains(t, err, "exception subprocess")
}

func TestTestStepsBranch(t *testing.T) {
	// T1 also leads to a step that calls a system: a message could take that way
	branch := `<bpmn2:callActivity id="B"><bpmn2:extensionElements>` + prop("activityType", "Send") + `</bpmn2:extensionElements></bpmn2:callActivity><bpmn2:sequenceFlow id="FB" sourceRef="T2" targetRef="B"/>` + end
	s, err := TestSteps(testFlow(branch, "", "Filter", "ExclusiveGateway", "Filter"), nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"T1"}, s[0].Until)
}
