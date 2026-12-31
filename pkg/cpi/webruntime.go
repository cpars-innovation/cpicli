package cpi

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// What the Web UI's monitor asks for one deployed artifact. The public API
// has no log level, and a user's Web UI session cannot use its
// ServiceEndpoints and undeploy.
const (
	componentDetailPath = "/Operations/com.sap.it.op.tmn.commands.dashboard.webui.IntegrationComponentDetailCommand"
	deleteContentPath   = "/Operations/com.sap.it.nm.commands.deploy.DeleteContentCommand"
)

// ComponentDetail is what the monitor shows of a deployed artifact.
type ComponentDetail struct {
	Endpoints []string // URLs a sender calls
	LogLevel  string   // INFO, ...: the level without trace
	// TraceUntil is when a running trace ends (zero: no trace).
	TraceUntil time.Time
}

// ComponentDetail reads the monitor's details of the artifact with this
// runtime ID (LocatedArtifact.RuntimeID, not the artifact ID).
func (r *Runtime) ComponentDetail(runtimeID, location string) (*ComponentDetail, error) {
	q := url.Values{"artifactId": {runtimeID}, "runtimeLocationId": {location}}
	resp, err := readOnlyCallWithBodyAndAcceptType(componentDetailPath+"?"+q.Encode(), nil, "Get details of a deployed artifact", "application/xml", r.exe)
	if err != nil {
		return nil, err
	}
	body, err := r.exe.ReadRespBody(resp)
	if err != nil {
		return nil, err
	}
	return parseComponentDetail(body)
}

// xmlNode reads a value whether SAP writes it as an attribute or an element.
type xmlNode struct {
	XMLName  xml.Name
	Attrs    []xml.Attr `xml:",any,attr"`
	Text     string     `xml:",chardata"`
	Children []xmlNode  `xml:",any"`
}

func (n xmlNode) value(name string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	for _, c := range n.Children {
		if c.XMLName.Local == name {
			return strings.TrimSpace(c.Text)
		}
	}
	return ""
}

func (n xmlNode) all(name string, visit func(xmlNode)) {
	for _, c := range n.Children {
		if c.XMLName.Local == name {
			visit(c)
		}
		c.all(name, visit)
	}
}

func parseComponentDetail(body []byte) (*ComponentDetail, error) {
	var root xmlNode
	if err := xml.Unmarshal(body, &root); err != nil {
		return nil, fmt.Errorf("details of a deployed artifact: %w", err)
	}
	d := &ComponentDetail{Endpoints: []string{}}
	root.all("endpointInstances", func(n xmlNode) {
		if u := n.value("endpointUrl"); u != "" {
			d.Endpoints = append(d.Endpoints, u)
		}
	})
	root.all("logConfiguration", func(n xmlNode) {
		d.LogLevel = n.value("logLevel")
		if n.value("traceActive") == "true" {
			d.TraceUntil, _ = ParseODataTime(n.value("traceExpiresAt"))
		}
	})
	return d, nil
}

// DeleteContent undeploys an artifact as the Web UI's monitor does. It
// returns at once; the artifact stays in the list until it has stopped.
func (r *Runtime) DeleteContent(a LocatedArtifact) error {
	if a.RuntimeID == "" || a.TenantID == "" {
		return fmt.Errorf("undeploy %s: the runtime list has no runtime or tenant ID for it", a.Id)
	}
	form := url.Values{"artifactIds": {a.RuntimeID}, "tenantId": {a.TenantID}}
	resp, err := r.exe.Exec(http.MethodPost, deleteContentPath, bytes.NewReader([]byte(form.Encode())),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Accept": "*/*"})
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		_, err = r.exe.LogError(resp, "Undeploy "+a.Id)
		return err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.Body.Close()
}
