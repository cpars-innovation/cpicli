package cpitest

import (
	"encoding/xml"
	"net/http"
	"strings"
	"time"
)

// runtimeLocations are the runtimes besides Cloud Integration that artifacts
// are bound to or run on.
func (m *Tenant) runtimeLocations() []string {
	seen := map[string]bool{}
	var out []string
	for _, id := range sortedKeys(m.Artifacts) {
		a := m.Artifacts[id]
		for _, l := range []string{a.RuntimeLocation, m.runtimeOf(a).location()} {
			if l != "" && l != cloudIntegration && !seen[l] {
				seen[l] = true
				out = append(out, l)
			}
		}
	}
	return out
}

// runtimeOf is what the runtime shows for a, without counting a read.
func (m *Tenant) runtimeOf(a *Artifact) *Runtime {
	if a.triggered && len(a.AfterDeploy) > 0 {
		return pick(a.AfterDeploy, a.runtimeGets)
	}
	return a.Runtime
}

func (rt *Runtime) location() string {
	if rt == nil || rt.Location == "" {
		return cloudIntegration
	}
	return rt.Location
}

// writeComponentsList answers the Web UI's IntegrationComponentsListCommand
// for one runtime location, in the tenant's XML shape.
func (m *Tenant) writeComponentsList(w http.ResponseWriter, location string) {
	type tag struct {
		Name  string `xml:"name,attr"`
		Value string `xml:"value,attr"`
	}
	type info struct {
		DeployState string `xml:"deployState"`
		DeployedOn  string `xml:"deployedOn,omitempty"`
		ID          string `xml:"id"`
		Name        string `xml:"name"`
		Semantic    string `xml:"semanticState"`
		Symbolic    string `xml:"symbolicName"`
		Location    string `xml:"runtimeLocationId"`
		TenantID    string `xml:"tenantId"`
		Tags        []tag  `xml:"tags"`
	}
	type response struct {
		XMLName   xml.Name `xml:"com.sap.it.op.tmn.commands.dashboard.webui.IntegrationComponentsListResponse"`
		Artifacts []info   `xml:"artifactInformations"`
	}
	var res response
	for _, id := range sortedKeys(m.Artifacts) {
		a := m.Artifacts[id]
		rt := m.runtimeOf(a)
		if rt == nil || rt.location() != location {
			continue
		}
		state := "DEPLOYED"
		if rt.Status == "ERROR" {
			state = "FAILED"
		}
		profile := "iflmap"
		if location != cloudIntegration {
			profile = location
		}
		in := info{DeployState: state, ID: "guid-" + id, Name: id, Semantic: rt.Status, Symbolic: id, Location: location, TenantID: "mock-tenant",
			Tags: []tag{{"SAP-BundleType", "IntegrationFlow"}, {"SAP-WorkspaceProfile", profile}, {"Bundle-Version", rt.Version}}}
		if !rt.DeployedOn.IsZero() {
			in.DeployedOn = rt.DeployedOn.UTC().Format(time.RFC3339Nano)
		}
		res.Artifacts = append(res.Artifacts, in)
	}
	w.Header().Set("Content-Type", "application/xml")
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(res)
}

// writeComponentDetail answers the Web UI's IntegrationComponentDetailCommand
// for a runtime ID, in the tenant's XML shape.
func (m *Tenant) writeComponentDetail(w http.ResponseWriter, runtimeID string) {
	id := strings.TrimPrefix(runtimeID, "guid-")
	a := m.Artifacts[id]
	if a == nil || m.runtimeOf(a) == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	type endpoint struct {
		URL      string `xml:"endpointUrl,attr"`
		Category string `xml:"endpointCategory,attr"`
	}
	type logConfig struct {
		Level   string `xml:"logLevel"`
		Active  bool   `xml:"traceActive"`
		Expires string `xml:"traceExpiresAt,omitempty"`
	}
	res := struct {
		XMLName   xml.Name   `xml:"com.sap.it.op.tmn.commands.dashboard.webui.IntegrationComponentDetailResponse"`
		Endpoints []endpoint `xml:"endpointInformation>endpointInstances"`
		Log       logConfig  `xml:"logConfiguration"`
	}{Log: logConfig{Level: "INFO"}}
	if a.EndpointURL != "" {
		res.Endpoints = []endpoint{{a.EndpointURL, "ENTRY_POINT"}}
	}
	switch level := m.LogLevels[id]["mplLogLevel"]; level {
	case "":
	case "TRACE":
		res.Log.Active, res.Log.Expires = true, time.Now().UTC().Add(10*time.Minute).Format(time.RFC3339Nano)
	default:
		res.Log.Level = level
	}
	w.Header().Set("Content-Type", "application/xml")
	_ = xml.NewEncoder(w).Encode(res)
}

// undeployArtifact removes id from the runtime (false: not deployed).
func (m *Tenant) undeployArtifact(id string) bool {
	a := m.Artifacts[id]
	if a == nil || a.Runtime == nil {
		return false
	}
	a.undeployed, a.undeployedGets = true, 0
	if m.Live {
		a.Runtime, a.undeployed, a.triggered = nil, false, false
		m.unregisterEndpoints(id, a)
	}
	return true
}
