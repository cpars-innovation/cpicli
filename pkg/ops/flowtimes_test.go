package ops

import (
	"fmt"
	"testing"
	"time"

	"github.com/cpars-innovation/cpicli/internal/cpitest"
	"github.com/cpars-innovation/cpicli/pkg/cpi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// slowTenant has 40 messages of Orders in the last hour, each of 1 s, but
// every tenth takes 10 s in the call, and 20 of 500 ms the hour before.
func slowTenant(t *testing.T) (*cpitest.Tenant, time.Time) {
	now := time.Now().UTC().Truncate(time.Second)
	var logs []cpitest.MessageLog
	for i := range 60 {
		took := time.Second
		if i%10 == 4 {
			took = 10 * time.Second
		}
		l := cpitest.MessageLog{Guid: fmt.Sprintf("m%d", i), Artifact: "Orders", Package: "P", Status: "COMPLETED", Start: now.Add(-time.Duration(i)*time.Minute - 30*time.Second)}
		if i >= 40 {
			took = time.Second / 2
			l.Start = l.Start.Add(-30 * time.Minute)
		}
		l.End = l.Start.Add(took)
		l.Steps = []cpitest.Step{
			{StepID: "a", ModelStepID: "Script_1", Activity: "Script", Status: "COMPLETED", From: 0, To: 100 * time.Millisecond},
			{StepID: "b", ModelStepID: "Process_2", Activity: "Process Call", Status: "COMPLETED", From: 100 * time.Millisecond, To: took - 100*time.Millisecond},
			{StepID: "c", ModelStepID: "Call_3#7_1", Activity: "Request Reply", Status: "COMPLETED", From: 200 * time.Millisecond, To: took - 200*time.Millisecond},
		}
		logs = append(logs, l)
	}
	mock := cpitest.NewTenant(t, map[string]*cpitest.Artifact{})
	mock.MessageLogSteps = [][]cpitest.MessageLog{logs}
	mock.FilterMessageLogs = true
	return mock, now
}

func TestFlowStatistics(t *testing.T) {
	mock, now := slowTenant(t)
	s, err := FlowStatisticsOf(mock.Executer(), MessageOverviewQuery{ArtifactID: "Orders", Since: now.Add(-time.Hour), Until: now, Buckets: 6, Previous: true})
	require.NoError(t, err)
	assert.Equal(t, 40, s.Total)
	assert.Equal(t, Durations{Count: 40, AvgMs: 1900, MedianMs: 1000, P95Ms: 10000, MinMs: 1000, MaxMs: 10000}, s.Times)
	require.NotNil(t, s.PreviousTimes)
	assert.Equal(t, int64(500), s.PreviousTimes.MedianMs)
	require.Len(t, s.BucketTimes, 6)
	for i, b := range s.BucketTimes {
		assert.Equal(t, s.Buckets[i].Total, b.Count)
	}
	require.Len(t, s.Slowest, 5)
	assert.Equal(t, "m4", s.Slowest[0].MessageGuid, "the newest of the slowest")
	require.Len(t, s.Samples, 12)
	assert.True(t, s.Samples[3].Slow)
	for _, m := range s.Samples[4:] {
		assert.Equal(t, int64(1000), m.DurationMs, "compared with usual messages only")
	}

	times, err := StepTimes(mock.Executer(), s.Samples)
	require.NoError(t, err)
	assert.Equal(t, 12, times.WithSteps)
	assert.Equal(t, 4, times.SlowWithSteps)
	assert.Equal(t, int64(100), times.RestMs, "after the last step")
	require.Len(t, times.Steps, 3)
	assert.Equal(t, StepTime{ID: "Call_3", Activity: "Request Reply", Messages: 12, Runs: 12, AvgMs: 600, MaxMs: 9600, Share: 60, SlowMs: 9600, SlowShare: 96}, times.Steps[0])
	assert.Equal(t, int64(200), times.Steps[1].AvgMs, "what the call inside took is not the process's own time")

	none, err := FlowStatisticsOf(mock.Executer(), MessageOverviewQuery{ArtifactID: "Billing", Since: now.Add(-time.Hour), Until: now, Previous: true})
	require.NoError(t, err)
	assert.Equal(t, Durations{}, none.Times)
	assert.Nil(t, none.PreviousTimes)
	assert.Empty(t, none.Samples)
	_, err = FlowStatisticsOf(mock.Executer(), MessageOverviewQuery{Since: now.Add(-time.Hour)})
	assert.Error(t, err)
	// one that is gone, and one whose steps were not recorded
	mock.MessageLogSteps[0][0].Steps = nil
	times, err = StepTimes(mock.Executer(), []TimedMessage{{MessageGuid: "gone"}, {MessageGuid: "m0", DurationMs: 1000}})
	require.NoError(t, err)
	assert.Equal(t, 2, times.Read)
	assert.Zero(t, times.WithSteps)
	assert.Empty(t, times.Steps)
}

func TestOwnTimes(t *testing.T) {
	at := time.Now()
	step := func(n int, branch string, from, to int) cpi.MessageRunStep {
		return cpi.MessageRunStep{ChildCount: n, BranchID: branch, Start: at.Add(time.Duration(from) * time.Millisecond), Stop: at.Add(time.Duration(to) * time.Millisecond)}
	}
	// two branches at the same time: both keep their time, the multicast around them has none
	own, all := ownTimes([]cpi.MessageRunStep{step(0, "", 0, 100), step(1, "x", 0, 100), step(2, "y", 20, 60), {ChildCount: 3, Start: at}})
	assert.Equal(t, []int64{0, 100, 40, 0}, own)
	assert.Equal(t, int64(100), all)
	// one after the other, with a gap
	own, all = ownTimes([]cpi.MessageRunStep{step(0, "", 0, 10), step(1, "", 30, 50)})
	assert.Equal(t, []int64{10, 20}, own)
	assert.Equal(t, int64(30), all)
}
