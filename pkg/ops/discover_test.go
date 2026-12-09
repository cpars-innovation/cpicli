package ops

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/cpars-innovation/cpicli/internal/cpitest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testIFlow = `<?xml version="1.0" encoding="UTF-8"?>
<bpmn2:definitions xmlns:bpmn2="http://www.omg.org/spec/BPMN/20100524/MODEL" xmlns:ifl="http:///com.sap.ifl.model/Ifl.xsd">
  <bpmn2:collaboration id="Collaboration_1">
    <bpmn2:extensionElements>
      <ifl:property><key>log</key><value>All events</value></ifl:property>
      <ifl:property><key>returnExceptionToSender</key><value>true</value></ifl:property>
    </bpmn2:extensionElements>
    <bpmn2:participant id="Participant_1" ifl:type="EndpointSender" name="Sender">
      <bpmn2:extensionElements>
        <ifl:property><key>cmdVariantUri</key><value>ctype::FlowstepVariant/cname::Sender</value></ifl:property>
      </bpmn2:extensionElements>
    </bpmn2:participant>
    <bpmn2:messageFlow id="MessageFlow_1" name="HTTPS">
      <bpmn2:extensionElements>
        <ifl:property><key>ComponentType</key><value>HTTPS</value></ifl:property>
        <ifl:property><key>urlPath</key><value>/orders/in</value></ifl:property>
        <ifl:property><key>direction</key><value>Sender</value></ifl:property>
        <ifl:property><key>cmdVariantUri</key><value>ctype::AdapterVariant/cname::sap:HTTPS/direction::Sender</value></ifl:property>
      </bpmn2:extensionElements>
    </bpmn2:messageFlow>
    <bpmn2:messageFlow id="MessageFlow_2" name="SFTP">
      <bpmn2:extensionElements>
        <ifl:property><key>ComponentType</key><value>SFTP</value></ifl:property>
        <ifl:property><key>direction</key><value>Receiver</value></ifl:property>
        <ifl:property><key>credentialName</key><value>SFTP_Orders</value></ifl:property>
        <ifl:property><key>cmdVariantUri</key><value>ctype::AdapterVariant/cname::sap:SFTP/direction::Receiver</value></ifl:property>
      </bpmn2:extensionElements>
    </bpmn2:messageFlow>
    <bpmn2:messageFlow id="MessageFlow_3" name="ProcessDirect">
      <bpmn2:extensionElements>
        <ifl:property><key>ComponentType</key><value>ProcessDirect</value></ifl:property>
        <ifl:property><key>direction</key><value>Receiver</value></ifl:property>
        <ifl:property><key>address</key><value>/billing/in</value></ifl:property>
        <ifl:property><key>cmdVariantUri</key><value>ctype::AdapterVariant/cname::sap:ProcessDirect/direction::Receiver</value></ifl:property>
      </bpmn2:extensionElements>
    </bpmn2:messageFlow>
  </bpmn2:collaboration>
  <bpmn2:process id="Process_1">
    <bpmn2:extensionElements>
      <ifl:property><key>cmdVariantUri</key><value>ctype::FlowElementVariant/cname::IntegrationProcess</value></ifl:property>
    </bpmn2:extensionElements>
    <bpmn2:callActivity id="CallActivity_1" name="Set headers">
      <bpmn2:extensionElements>
        <ifl:property><key>headerTable</key><value>&lt;row&gt;&lt;cell id='Name'&gt;SAP_ApplicationID&lt;/cell&gt;&lt;/row&gt;</value></ifl:property>
        <ifl:property><key>propertyTable</key><value>&lt;row&gt;&lt;cell id='Name'&gt;orderId&lt;/cell&gt;&lt;/row&gt;</value></ifl:property>
        <ifl:property><key>cmdVariantUri</key><value>ctype::FlowstepVariant/cname::Enricher/version::1.5.1</value></ifl:property>
      </bpmn2:extensionElements>
    </bpmn2:callActivity>
    <bpmn2:callActivity id="CallActivity_2" name="Log">
      <bpmn2:extensionElements>
        <ifl:property><key>script</key><value>logPayload.groovy</value></ifl:property>
        <ifl:property><key>cmdVariantUri</key><value>ctype::FlowstepVariant/cname::GroovyScript/version::1.1.2</value></ifl:property>
      </bpmn2:extensionElements>
    </bpmn2:callActivity>
    <bpmn2:subProcess id="SubProcess_1" name="Exception Subprocess">
      <bpmn2:extensionElements>
        <ifl:property><key>cmdVariantUri</key><value>ctype::FlowElementVariant/cname::ErrorEventSubProcessTemplate/version::1.1.0</value></ifl:property>
      </bpmn2:extensionElements>
      <bpmn2:callActivity id="CallActivity_3" name="Log error">
        <bpmn2:extensionElements>
          <ifl:property><key>cmdVariantUri</key><value>ctype::FlowstepVariant/cname::GroovyScript/version::1.1.2</value></ifl:property>
        </bpmn2:extensionElements>
      </bpmn2:callActivity>
    </bpmn2:subProcess>
  </bpmn2:process>
</bpmn2:definitions>`

const testScript = `import com.sap.gateway.ip.core.customdev.util.Message
def Message processData(Message message) {
    def log = messageLogFactory.getMessageLog(message)
    log.addCustomHeaderProperty("OrderId", "1")
    log.addAttachmentAsString("payload", message.getBody(String), "text/plain")
    return message
}
`

func testIFlowFiles(id string) map[string]string {
	return map[string]string{
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\nBundle-SymbolicName: " + id + "; singleton:=true\nBundle-Name: " + id + " Flow\nBundle-Version: 1.0.3\nSAP-BundleType: IntegrationFlow\n",
		"src/main/resources/scenarioflows/integrationflow/" + id + ".iflw": testIFlow,
		"src/main/resources/script/logPayload.groovy":                      testScript,
		"src/main/resources/mapping/Order.mmap":                            "x",
		"src/main/resources/parameters.prop":                               "#comment\nReceiver\\ Host=sftp.example.com\nDirectory=/in\n",
	}
}

func TestAnalyzeIFlow(t *testing.T) {
	fsys := fstest.MapFS{}
	for name, content := range testIFlowFiles("Orders_In") {
		fsys[name] = &fstest.MapFile{Data: []byte(content)}
	}
	f, err := AnalyzeIFlow(fsys)
	require.NoError(t, err)
	assert.Equal(t, "Orders_In", f.ID)
	assert.Equal(t, "Orders_In Flow", f.Name)
	assert.Equal(t, "1.0.3", f.Version)
	assert.Equal(t, []string{"HTTPS"}, f.SenderAdapters)
	assert.Equal(t, []string{"ProcessDirect", "SFTP"}, f.ReceiverAdapters)
	assert.Equal(t, []Trigger{{Adapter: "HTTPS", Address: "/orders/in"}}, f.Triggers)
	assert.Equal(t, []string{"/billing/in"}, f.ProcessDirectCalls)
	assert.Equal(t, map[string]int{"Enricher": 1, "GroovyScript": 2, "ErrorEventSubProcessTemplate": 1}, f.Steps)
	assert.True(t, f.ExceptionSubprocess)
	assert.Equal(t, "All events", f.LogLevel)
	assert.Equal(t, "true", f.ReturnExceptionToSender)
	assert.Equal(t, []string{"Directory", "Receiver Host"}, f.Parameters)
	assert.Equal(t, []string{"SFTP_Orders"}, f.CredentialRefs)

	// SAP's SFTP receiver names the credential in credential_name.
	files := testIFlowFiles("Orders_In")
	for name, content := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(strings.ReplaceAll(content, "<key>credentialName</key>", "<key>credential_name</key>"))}
	}
	f, err = AnalyzeIFlow(fsys)
	require.NoError(t, err)
	assert.Equal(t, []string{"SFTP_Orders"}, f.CredentialRefs)
	assert.Equal(t, []string{"SAP_ApplicationID"}, f.HeadersSet)
	assert.Equal(t, []string{"orderId"}, f.PropertiesSet)
	assert.Equal(t, map[string]int{"script": 1, "mapping": 1}, f.Resources)
	require.Len(t, f.Scripts, 1)
	s := f.Scripts[0]
	assert.Equal(t, "groovy", s.Language)
	assert.Equal(t, 7, s.Lines)
	assert.Equal(t, []string{"OrderId"}, s.CustomHeaders)
	assert.True(t, s.LogsAttachments)
	assert.Len(t, s.Hash, 12)
}

func zipFiles(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, err = w.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func TestDiscoverTenant(t *testing.T) {
	mock := cpitest.NewTenant(t, map[string]*cpitest.Artifact{
		"Orders_In":  {Type: "Integration", DesignVersion: "1.0.3", Package: "SalesOrders", Name: "Orders In", Zip: zipFiles(t, testIFlowFiles("Orders_In")), Runtime: &cpitest.Runtime{Version: "1.0.3", Status: "STARTED"}},
		"Orders_Out": {Type: "Integration", DesignVersion: "1", Package: "SalesOrders", Zip: zipFiles(t, testIFlowFiles("Orders_Out"))},
		"Broken":     {Type: "Integration", DesignVersion: "1", Package: "SalesOrders"},
		"OrderMap":   {Type: "MessageMapping", DesignVersion: "1", Package: "SalesOrders"},
		"Other":      {Type: "Integration", DesignVersion: "1", Package: "Other", Zip: zipFiles(t, testIFlowFiles("Other"))},
	})
	mock.Packages = []cpitest.Package{{ID: "SalesOrders", Name: "Sales Orders"}, {ID: "Other"}}

	d, err := DiscoverTenant(context.Background(), mock.Executer(), "tenant", DiscoverOptions{PackageIDs: []string{"SalesOrders", "Missing"}})
	require.NoError(t, err)
	require.Len(t, d.Packages, 1)
	assert.Equal(t, map[string]int{"Integration": 3, "MessageMapping": 1}, d.Packages[0].Artifacts)
	require.Len(t, d.IFlows, 3)
	byID := map[string]IFlowFacts{}
	for _, f := range d.IFlows {
		byID[f.ID] = f
	}
	assert.Equal(t, "STARTED", byID["Orders_In"].RuntimeStatus)
	assert.Equal(t, "SalesOrders", byID["Orders_In"].PackageID)
	assert.NotEmpty(t, byID["Broken"].Error)
	assert.Contains(t, d.Errors, "package Missing not found")

	s := d.Summary
	assert.Equal(t, 3, s.IFlows)
	assert.Equal(t, []Count{{"HTTPS", 2}}, s.SenderAdapters)
	assert.Equal(t, 2, s.WithExceptionSubprocess)
	assert.Equal(t, []Count{{"SFTP_Orders", 2}}, s.CredentialRefs)
	assert.Equal(t, []Count{{"OrderId", 2}}, s.CustomHeaderProperties)
	require.Len(t, s.SharedScripts, 1)
	assert.Equal(t, []string{"Orders_In", "Orders_Out"}, s.SharedScripts[0].IFlows)
	assert.Equal(t, []Count{{"Orders", 2}}, s.IFlowNaming.Prefixes[:1])
	assert.Equal(t, 2, s.IFlowNaming.Separators["underscore"])
	// read only: no modifying request reached the tenant
	for _, r := range mock.Requests() {
		assert.Regexp(t, `^GET `, r)
	}
}

func TestDiscoverDir(t *testing.T) {
	root := t.TempDir()
	for _, id := range []string{"Orders_In", "Orders_Out"} {
		for name, content := range testIFlowFiles(id) {
			p := filepath.Join(root, "SalesOrders", id, filepath.FromSlash(name))
			require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
			require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
		}
	}
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".git", "x", "META-INF"), 0o755))

	d, err := DiscoverDir(context.Background(), root)
	require.NoError(t, err)
	require.Len(t, d.IFlows, 2)
	assert.Equal(t, "SalesOrders/Orders_In", d.IFlows[0].Path)
	assert.Equal(t, "SalesOrders", d.IFlows[0].PackageID)
	assert.Equal(t, []DiscoveredPackage{{ID: "SalesOrders", Artifacts: map[string]int{"Integration": 2}}}, d.Packages)
	assert.Empty(t, d.Errors)

	_, err = DiscoverDir(context.Background(), filepath.Join(root, "missing"))
	require.Error(t, err)
}

// Discovery leaves out cpictl's test tooling, describes each exception
// subprocess and counts script steps by where their script lives.
func TestDiscoverDirStructure(t *testing.T) {
	root := t.TempDir()
	prop := func(k, v string) string {
		return "<ifl:property><key>" + k + "</key><value>" + v + "</value></ifl:property>"
	}
	model := `<?xml version="1.0" encoding="UTF-8"?>
<bpmn2:definitions xmlns:bpmn2="http://www.omg.org/spec/BPMN/20100524/MODEL" xmlns:ifl="http:///com.sap.ifl.model/Ifl.xsd">
<bpmn2:collaboration id="C"><bpmn2:extensionElements>` + prop("log", "All events") + `</bpmn2:extensionElements></bpmn2:collaboration>
<bpmn2:process id="Process_1" name="Integration Process">
<bpmn2:extensionElements>` + prop("cmdVariantUri", "ctype::FlowElementVariant/cname::IntegrationProcess/version::1.2.0") + `</bpmn2:extensionElements>
<bpmn2:callActivity id="S1" name="Common"><bpmn2:extensionElements>` + prop("activityType", "Script") + prop("scriptBundleId", "Shared_Scripts") +
		prop("script", "log.groovy") + prop("cmdVariantUri", "ctype::FlowstepVariant/cname::GroovyScript/version::1.1.2") + `</bpmn2:extensionElements></bpmn2:callActivity>
<bpmn2:callActivity id="S2" name="Local"><bpmn2:extensionElements>` + prop("activityType", "Script") + prop("script", "x.groovy") +
		prop("cmdVariantUri", "ctype::FlowstepVariant/cname::GroovyScript/version::1.1.2") + `</bpmn2:extensionElements></bpmn2:callActivity>
<bpmn2:subProcess id="Sub" name="Exception Subprocess 1"><bpmn2:extensionElements>` + prop("cmdVariantUri", "ctype::FlowElementVariant/cname::ErrorEventSubProcessTemplate/version::1.1.0") + `</bpmn2:extensionElements>
<bpmn2:startEvent id="ES" name="Error Start"><bpmn2:extensionElements>` + prop("cmdVariantUri", "ctype::FlowElementVariant/cname::ErrorStartEvent/version::1.0") + `</bpmn2:extensionElements></bpmn2:startEvent>
<bpmn2:endEvent id="EE" name="End"><bpmn2:extensionElements>` + prop("cmdVariantUri", "ctype::FlowElementVariant/cname::MessageEndEvent/version::1.0") + `</bpmn2:extensionElements></bpmn2:endEvent>
</bpmn2:subProcess>
</bpmn2:process>
</bpmn2:definitions>
`
	for _, id := range []string{"Orders_In", "CPICTL_Test_Harness"} {
		writeFlow(t, filepath.Join(root, "P", id), map[string]string{
			"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\nBundle-SymbolicName: " + id + "\nBundle-Version: 1.0.0\nSAP-BundleType: IntegrationFlow\n",
			"src/main/resources/scenarioflows/integrationflow/" + id + ".iflw": model,
		})
	}
	d, err := DiscoverDir(context.Background(), root)
	require.NoError(t, err)
	require.Len(t, d.IFlows, 1)
	assert.Equal(t, []string{"CPICTL_Test_Harness"}, d.SkippedTestTooling)
	f := d.IFlows[0]
	assert.Equal(t, []ExceptionSubprocessFacts{{Name: "Exception Subprocess 1", Process: "Integration Process", Ends: []string{"MessageEndEvent"}}}, f.ExceptionSubprocesses)
	assert.Equal(t, 2, f.ScriptSteps)
	s := d.Summary
	assert.Equal(t, 1, s.EmptyExceptionSubprocess)
	assert.Equal(t, []Count{{"MessageEndEvent", 1}}, s.ExceptionSubprocessEnds)
	assert.Equal(t, map[string]int{"collection": 1, "local": 1}, s.ScriptSteps)
	assert.Equal(t, []Count{{"Shared_Scripts/log.groovy", 1}}, s.CollectionScriptCalls)
}

// Package folders linked in from other repositories are followed, a link
// loop is walked once, and a folder with content but no artifact fails
// instead of writing an empty discovery (cpicli#98).
func TestDiscoverDirFollowsSymlinks(t *testing.T) {
	repoA, repoB, combined := t.TempDir(), t.TempDir(), t.TempDir()
	for root, id := range map[string]string{repoA: "Orders_In", repoB: "Billing_Out"} {
		for name, content := range testIFlowFiles(id) {
			p := filepath.Join(root, "Pkg_"+id, id, filepath.FromSlash(name))
			require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
			require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
		}
	}
	if err := os.Symlink(filepath.Join(repoA, "Pkg_Orders_In"), filepath.Join(combined, "Pkg_Orders_In")); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	require.NoError(t, os.Symlink(filepath.Join(repoB, "Pkg_Billing_Out"), filepath.Join(combined, "Pkg_Billing_Out")))
	require.NoError(t, os.Symlink(combined, filepath.Join(combined, "loop")))                               // a loop
	require.NoError(t, os.Symlink(filepath.Join(combined, "nowhere"), filepath.Join(combined, "dangling"))) // broken

	d, err := DiscoverDir(context.Background(), combined)
	require.NoError(t, err)
	assert.Equal(t, 2, d.Summary.IFlows)
	assert.Equal(t, []string{"Pkg_Billing_Out", "Pkg_Orders_In"}, []string{d.Packages[0].ID, d.Packages[1].ID})
	assert.Len(t, d.Errors, 1, "the dangling link is reported")

	// other commands do not follow links
	n := 0
	require.NoError(t, WalkLocalArtifacts(context.Background(), combined, func(LocalArtifact) { n++ }, func(error) {}))
	assert.Zero(t, n)

	empty := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(empty, "README.md"), []byte("x"), 0o644))
	_, err = DiscoverDir(context.Background(), empty)
	assert.ErrorContains(t, err, "no artifact folder")
}

// Search finds what a package, a flow and a script say they are for: the
// package's short text and description, the flow's description and the
// script's file header beyond its first sentence (cpicli#100).
func TestDiscoverIndexesDescriptions(t *testing.T) {
	root := t.TempDir()
	model := `<?xml version="1.0" encoding="UTF-8"?>
<bpmn2:definitions xmlns:bpmn2="http://www.omg.org/spec/BPMN/20100524/MODEL" xmlns:ifl="http:///com.sap.ifl.model/Ifl.xsd">
<bpmn2:collaboration id="C"><bpmn2:documentation id="D" textFormat="text/plain">Replicates customer master data to the CRM.</bpmn2:documentation></bpmn2:collaboration>
<bpmn2:process id="P"><bpmn2:subProcess id="S"><bpmn2:documentation>not the flow's</bpmn2:documentation></bpmn2:subProcess></bpmn2:process>
</bpmn2:definitions>`
	writeFlow(t, filepath.Join(root, "Customers", "Customer_Sync"), map[string]string{
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\nBundle-SymbolicName: Customer_Sync\nBundle-Version: 1.0.0\nSAP-BundleType: IntegrationFlow\n",
		"src/main/resources/scenarioflows/integrationflow/Customer_Sync.iflw": model,
		"src/main/resources/script/check.groovy": "/**\n * Validates the payload.\n * Rejects orders without a deliverable incoterm.\n */\nimport com.sap.gateway.ip.core.customdev.util.Message\n\n" +
			"/** Processes the message. */\ndef Message processData(Message message) { message }\n",
		"src/main/resources/script/util.js": "// Converts timestamps between epoch and ISO formats.\nfunction f() {}\n",
		// the doc comment after the imports (#103)
		"src/main/resources/script/rows.groovy": "import com.sap.gateway.ip.core.customdev.util.Message\nimport groovy.transform.Field\n\n" +
			"/**\n * Maps the source rows to the outbound message, normalised to quarter-hour granularity.\n */\n" +
			"@Field final int CUTOFF = 2020\ndef Message processData(Message message) { message }\n",
	})
	require.NoError(t, os.WriteFile(filepath.Join(root, "Customers", "Customers.json"),
		[]byte(`{"d":{"Id":"Customers","Name":"Customer Master","ShortText":"Golden record","Description":"<p>Owned by the <b>MDM</b> team &amp; friends</p>"}}`), 0o644))

	d, err := DiscoverDir(context.Background(), root)
	require.NoError(t, err)
	require.Len(t, d.IFlows, 1)
	assert.Equal(t, "Replicates customer master data to the CRM.", d.IFlows[0].Description)
	assert.Equal(t, DiscoveredPackage{ID: "Customers", Name: "Customer Master", ShortText: "Golden record",
		Description: "<p>Owned by the <b>MDM</b> team &amp; friends</p>", Artifacts: map[string]int{"Integration": 1}}, d.Packages[0])

	g := BuildGraph(d)
	for query, want := range map[string]string{
		"deliverable incoterm": "script:",           // the header, beyond the summary
		"epoch":                "script:",           // a JavaScript header
		"granularity":          "script:",           // a header after the imports
		"golden record":        "package:Customers", // short text
		"mdm team & friends":   "package:Customers", // description, tags removed
		"crm":                  "iflow:Customer_Sync",
	} {
		res, err := g.Search(query, nil, 10)
		require.NoError(t, err)
		require.NotEmpty(t, res.Matches, query)
		assert.Contains(t, res.Matches[0].ID, want, query)
	}
	pkg, _ := g.Node("package:Customers")
	assert.Equal(t, "Owned by the MDM team & friends", pkg.Attrs["description"])
	res, _ := g.Search("not the flow's", nil, 10)
	assert.Empty(t, res.Matches, "a subprocess's documentation is not the flow's")
	for _, n := range g.Nodes {
		if n.Type == NodeScript && n.Name == "check.groovy" {
			assert.Equal(t, "Validates the payload.", n.Attrs["summary"])
		}
	}
}

func TestPlainText(t *testing.T) {
	assert.Equal(t, "a b", plainText("<p>a</p>\n\n<p>b</p>"))
	long := plainText(strings.Repeat("ä", 600))
	assert.Equal(t, maxDescription, len([]rune(long)))
	assert.True(t, strings.HasSuffix(long, "…"))
}
