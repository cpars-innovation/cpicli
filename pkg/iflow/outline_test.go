package iflow

import (
	"strings"
	"testing"
)

func TestOutline(t *testing.T) {
	model := readDemoFlow(t)
	out, err := Outline([]byte(model))
	if err != nil {
		t.Fatal(err)
	}
	m, err := Parse([]byte(model))
	if err != nil {
		t.Fatal(err)
	}
	for _, list := range [][]*Element{m.Adapters, m.Participants} {
		for _, e := range list {
			if e.ProcessRef == "" && !strings.Contains(out, e.ID) {
				t.Errorf("%s is missing", e.ID)
			}
		}
	}
	for id := range m.Elements {
		if !strings.Contains(out, "["+id+"]") && !strings.Contains(out, " "+id) {
			t.Errorf("%s is missing", id)
		}
	}
	for _, f := range m.Flows {
		if !strings.Contains(out, " -> "+f.Target) {
			t.Errorf("the way to %s is missing", f.Target)
		}
	}
	if strings.Contains(out, "BPMNShape") || strings.Contains(out, "ctype::") {
		t.Error("the drawing or component versions are in the outline")
	}
	if len(out)*3 > len(model) {
		t.Errorf("%d of %d bytes: not short", len(out), len(model))
	}
}

func TestOutlineHidesSecretsAndKeepsConditions(t *testing.T) {
	out, err := Outline([]byte(`<d xmlns:ifl="i"><process id="P" name="Main">
<exclusiveGateway id="G" name="Is it&#10;new?"/><callActivity id="A"><extensionElements><ifl:property><key>credentialName</key><value>SFTP_User</value></ifl:property><ifl:property><key>password</key><value>{{PW}}</value></ifl:property><ifl:property><key>clientSecret</key><value>hunter2</value></ifl:property></extensionElements></callActivity>
<sequenceFlow id="S" sourceRef="G" targetRef="A"><conditionExpression>${header.x} = '1'</conditionExpression></sequenceFlow><sequenceFlow id="T" sourceRef="G" targetRef="A"/></process></d>`))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"Is it new?" [G] -> A [S] if ${header.x} = '1', -> A without condition`, "clientSecret: ••••", "credentialName: SFTP_User", "password: {{PW}}"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "hunter2") {
		t.Error("secret shown")
	}
	if _, err := Outline([]byte("<a")); err == nil {
		t.Error("broken XML must fail")
	}
}
