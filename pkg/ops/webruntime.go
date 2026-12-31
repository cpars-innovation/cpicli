package ops

import (
	"errors"
	"time"

	"github.com/cpars-innovation/cpicli/pkg/cpi"
	"github.com/cpars-innovation/cpicli/pkg/httpclnt"
)

// FlowStatus is the runtime state of one artifact as the Web UI's monitor
// shows it.
type FlowStatus struct {
	ID       string `json:"id"`
	Deployed bool   `json:"deployed"`
	Status   string `json:"status,omitempty"` // STARTED, STARTING, ERROR, STOPPING, ...
	Version  string `json:"version,omitempty"`
	// DeployedOn is nil when the tenant does not say.
	DeployedOn *time.Time `json:"deployedOn,omitempty"`
	DeployedBy string     `json:"deployedBy,omitempty"`
	// Error is why it did not start.
	Error     string   `json:"error,omitempty"`
	Endpoints []string `json:"endpoints"`
	LogLevel  string   `json:"logLevel,omitempty"`
	// TraceUntil is when a running trace ends.
	TraceUntil *time.Time `json:"traceUntil,omitempty"`
	// Incomplete is why addresses and log level could not be read.
	Incomplete string `json:"incomplete,omitempty"`
}

// GetFlowStatus reads the state of an artifact on the Cloud Integration
// runtime, with its addresses and log level.
func GetFlowStatus(exe *httpclnt.HTTPExecuter, id string) (*FlowStatus, error) {
	rt := cpi.NewRuntime(exe)
	a, err := located(rt, id)
	res := &FlowStatus{ID: id, Endpoints: []string{}}
	if err != nil || a == nil {
		return res, err
	}
	res.Deployed, res.Status, res.Version, res.DeployedBy = true, a.Status, a.Version, a.DeployedBy
	if !a.DeployedOn.IsZero() {
		res.DeployedOn = &a.DeployedOn
	}
	if a.Status == "ERROR" || a.DeployState == "FAILED" {
		if res.Error, err = rt.GetErrorInfo(id); err != nil {
			res.Error = ""
		}
	}
	d, err := rt.ComponentDetail(a.RuntimeID, a.Location)
	if err != nil {
		if httpclnt.IsAuthError(err) {
			return nil, err
		}
		res.Incomplete = err.Error()
		return res, nil
	}
	res.Endpoints, res.LogLevel = d.Endpoints, d.LogLevel
	if !d.TraceUntil.IsZero() {
		res.TraceUntil = &d.TraceUntil
	}
	return res, nil
}

func located(rt *cpi.Runtime, id string) (*cpi.LocatedArtifact, error) {
	arts, err := rt.LocationArtifacts(cpi.CloudIntegrationLocation)
	if err != nil {
		return nil, err
	}
	for i := range arts {
		if arts[i].Id == id {
			return &arts[i], nil
		}
	}
	return nil, nil
}

// NewWebTenant returns a Tenant for the session of a Web UI user: it
// undeploys as the monitor does, because the public API's undeploy is not
// offered there.
func NewWebTenant(exe *httpclnt.HTTPExecuter) Tenant {
	return &webTenant{apiTenant{exe: exe, rt: cpi.NewRuntime(exe)}}
}

type webTenant struct{ apiTenant }

func (t *webTenant) Undeploy(id string) error {
	a, err := located(t.rt, id)
	if err != nil {
		return err
	}
	if a == nil {
		return errors.New(id + " is not in the list of deployed content")
	}
	return t.rt.DeleteContent(*a)
}
