package cpitest

import (
	"net/url"
	"testing"
)

// The status filter works together with the flow and with paging.
func TestFilterMessageLogs_Status(t *testing.T) {
	logs := []MessageLog{{Guid: "1", Artifact: "A", Status: "FAILED"}, {Guid: "2", Artifact: "A", Status: "COMPLETED"},
		{Guid: "3", Artifact: "B", Status: "FAILED"}, {Guid: "4", Artifact: "A", Status: "ESCALATED"}}
	got, total := filterMessageLogs(logs, url.Values{"$top": {"1"}, "$skip": {"1"},
		"$filter": {"IntegrationFlowName eq 'A' and (Status eq 'FAILED' or Status eq 'ESCALATED')"}})
	if total != 2 || len(got) != 1 || got[0].Guid != "4" {
		t.Fatalf("total %d, got %+v", total, got)
	}
}
