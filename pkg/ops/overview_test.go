package ops

import (
	"fmt"
	"testing"
	"time"

	"github.com/cpars-innovation/cpicli/internal/cpitest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// busyTenant has 300 messages in 5 hours: one a minute, every tenth failed,
// one of Billing among them.
func busyTenant(t *testing.T) (*cpitest.Tenant, time.Time) {
	now := time.Now().UTC().Truncate(time.Second)
	var logs []cpitest.MessageLog
	for i := range 300 {
		l := cpitest.MessageLog{Guid: fmt.Sprintf("m%d", i), Artifact: "Orders", Package: "P", Status: "COMPLETED", CorrelationID: fmt.Sprintf("c%d", i/2), Start: now.Add(-time.Duration(i)*time.Minute - 30*time.Second)}
		l.End = l.Start.Add(2 * time.Second)
		if i%10 == 3 {
			l.Status, l.ErrorText = "FAILED", fmt.Sprintf("No price for order %d", 1000000+i)
		}
		if i == 93 {
			l.Artifact, l.ErrorText, l.ApplicationID = "Billing", "Connection refused", "order/93"
		}
		logs = append(logs, l)
	}
	mock := cpitest.NewTenant(t, map[string]*cpitest.Artifact{})
	mock.MessageLogSteps = [][]cpitest.MessageLog{logs}
	mock.FilterMessageLogs = true
	return mock, now
}

func TestOverviewMessages(t *testing.T) {
	mock, now := busyTenant(t)
	q := MessageOverviewQuery{Since: now.Add(-5 * time.Hour), Until: now, Buckets: 5}
	all, err := OverviewMessages(mock.Executer(), q)
	require.NoError(t, err)
	assert.Equal(t, 300, all.Total)
	assert.Equal(t, 300, all.Read)
	assert.Equal(t, 30, all.Failed)
	require.Len(t, all.Buckets, 5)
	for _, b := range all.Buckets {
		assert.Equal(t, 60, b.Total)
		assert.Equal(t, 6, b.Failed)
	}
	require.Len(t, all.Flows, 2)
	assert.Equal(t, 299, all.Flows[0].Total)
	assert.Equal(t, 29, all.Flows[0].Failed)
	assert.Equal(t, int64(2000), all.Flows[0].AvgDurationMs)
	require.Len(t, all.Failures, 2)
	assert.Equal(t, 29, all.Failures[0].Failed)
	require.Len(t, all.Failures[0].Reasons, 1, "the order number does not make another reason")
	assert.Equal(t, 29, all.Failures[0].Reasons[0].Count)
	assert.Equal(t, "m3", all.Failures[0].Reasons[0].MessageGuid, "the newest")

	// more messages than are read: the counts stay right, and the flow with
	// one failure keeps its reason
	q.MaxMessages, q.MaxFailures, q.ErrorSamples = 50, 12, 4
	part, err := OverviewMessages(mock.Executer(), q)
	require.NoError(t, err)
	assert.Equal(t, 300, part.Total)
	assert.Equal(t, 50, part.Read)
	assert.Equal(t, 30, part.Failed)
	assert.Equal(t, 12, part.FailuresRead)
	assert.Equal(t, all.Buckets, part.Buckets)
	require.Len(t, part.Failures, 2)
	assert.Equal(t, 3, part.Failures[0].Sampled)
	assert.Equal(t, "Connection refused", part.Failures[1].Reasons[0].Text)

	hour, err := OverviewMessages(mock.Executer(), MessageOverviewQuery{Since: now.Add(-time.Hour), Until: now, Previous: true, ArtifactID: "Orders"})
	require.NoError(t, err)
	assert.Equal(t, 60, hour.Total)
	assert.Equal(t, &TrafficCount{Total: 59, Failed: 5}, hour.Previous, "the 93rd belongs to Billing")
	assert.Nil(t, all.Previous)

	none, err := OverviewMessages(mock.Executer(), MessageOverviewQuery{Since: now.Add(-9 * time.Hour), Until: now.Add(-8 * time.Hour)})
	require.NoError(t, err)
	assert.Zero(t, none.Total)
	assert.Empty(t, none.Flows)
	_, err = OverviewMessages(mock.Executer(), MessageOverviewQuery{})
	assert.Error(t, err)
}

func TestMessagesOfID(t *testing.T) {
	mock, _ := busyTenant(t)
	for id, want := range map[string][]string{"m7": {"m7"}, "c2": {"m4", "m5"}, "order/93": {"m93"}, "nothing": {}} {
		l, err := MessagesOfID(mock.Executer(), id)
		require.NoError(t, err)
		got := []string{}
		for _, m := range l.Logs {
			got = append(got, m.MessageGuid)
		}
		assert.Equal(t, want, got, id)
	}
	_, err := MessagesOfID(mock.Executer(), " ")
	assert.Error(t, err)
}
