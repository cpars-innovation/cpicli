package ops

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/cpars-innovation/cpicli/internal/output"
	"github.com/cpars-innovation/cpicli/pkg/cpi"
	"github.com/cpars-innovation/cpicli/pkg/httpclnt"
)

const (
	previousTimes = MaxMessageLogs // messages read of the window before
	slowestShown  = 5
	usualSamples  = 8 // messages whose steps are read, and the slowest besides
	slowSamples   = 4
	maxSamples    = 50
)

// Durations describes how long messages took. The percentiles are times that
// a message really took (nearest rank).
type Durations struct {
	Count    int   `json:"count"`
	AvgMs    int64 `json:"avgMs"`
	MedianMs int64 `json:"medianMs"`
	P95Ms    int64 `json:"p95Ms"`
	MinMs    int64 `json:"minMs"`
	MaxMs    int64 `json:"maxMs"`
}

// TimedMessage is an ended message and how long it took. Slow marks the
// slowest ones among the samples.
type TimedMessage struct {
	MessageGuid string    `json:"messageGuid"`
	Start       time.Time `json:"start"`
	DurationMs  int64     `json:"durationMs"`
	Status      string    `json:"status"`
	Slow        bool      `json:"slow,omitempty"`
}

// FlowStatistics are the numbers of one flow in a time window. Times,
// BucketTimes (one per bucket) and Slowest cover the ended ones of the Read
// newest messages, PreviousTimes the newest 200 of the window before.
// Samples are the messages worth reading the steps of, see StepTimes.
type FlowStatistics struct {
	*MessageOverview
	Times         Durations      `json:"times"`
	PreviousTimes *Durations     `json:"previousTimes,omitempty"`
	BucketTimes   []Durations    `json:"bucketTimes"`
	Slowest       []TimedMessage `json:"slowest"`
	Samples       []TimedMessage `json:"samples"`
}

// FlowStatisticsOf reads the numbers of the flow q.ArtifactID. The effort is
// that of OverviewMessages and one request more with q.Previous.
func FlowStatisticsOf(exe *httpclnt.HTTPExecuter, q MessageOverviewQuery) (*FlowStatistics, error) {
	if q.ArtifactID == "" {
		return nil, output.Usagef("a flow is needed")
	}
	o, logs, err := overviewMessages(exe, q)
	if err != nil {
		return nil, err
	}
	timed := timedMessages(logs)
	res := &FlowStatistics{MessageOverview: o, Times: durationsOf(timed), BucketTimes: make([]Durations, len(o.Buckets))}
	parts := make([][]TimedMessage, len(o.Buckets))
	size := o.Until.Sub(o.Since) / time.Duration(len(o.Buckets))
	for _, m := range timed {
		i := min(max(int(m.Start.Sub(o.Since)/size), 0), len(parts)-1)
		parts[i] = append(parts[i], m)
	}
	for i := range parts {
		res.BucketTimes[i] = durationsOf(parts[i])
	}
	if o.Previous != nil && o.Previous.Total > 0 {
		before, _, err := newestLogs(exe, cpi.MessageLogQuery{ArtifactID: q.ArtifactID, Since: o.Since.Add(-o.Until.Sub(o.Since)), Until: o.Since.Add(-time.Millisecond)}, previousTimes)
		if err != nil {
			return nil, err
		}
		d := durationsOf(timedMessages(before))
		res.PreviousTimes = &d
	}
	slow := slowestFirst(timed)
	res.Slowest = slices.Clone(slow[:min(slowestShown, len(slow))])
	res.Samples = samplesOf(timed, slow)
	return res, nil
}

// timedMessages are those of logs that ended, in the same order.
func timedMessages(logs []cpi.MessageLog) []TimedMessage {
	out := []TimedMessage{}
	for _, l := range logs {
		if l.LogStart.IsZero() || l.LogEnd.Before(l.LogStart) || !slices.Contains(FinalMessageStatuses, l.Status) {
			continue
		}
		out = append(out, TimedMessage{MessageGuid: l.MessageGuid, Start: l.LogStart, DurationMs: l.LogEnd.Sub(l.LogStart).Milliseconds(), Status: l.Status})
	}
	return out
}

func durationsOf(messages []TimedMessage) Durations {
	n := len(messages)
	if n == 0 {
		return Durations{}
	}
	all := make([]int64, n)
	sum := int64(0)
	for i, m := range messages {
		all[i] = m.DurationMs
		sum += m.DurationMs
	}
	slices.Sort(all)
	rank := func(percent int) int64 { return all[(n*percent+99)/100-1] }
	return Durations{Count: n, AvgMs: sum / int64(n), MedianMs: rank(50), P95Ms: rank(95), MinMs: all[0], MaxMs: all[n-1]}
}

func slowestFirst(messages []TimedMessage) []TimedMessage {
	out := slices.Clone(messages)
	slices.SortStableFunc(out, func(a, b TimedMessage) int { return cmp.Compare(b.DurationMs, a.DurationMs) })
	return out
}

// samplesOf picks the slowest messages and, for comparison, others spread
// evenly over the time. With few messages, or when all take about as long,
// none is called slow.
func samplesOf(timed, slow []TimedMessage) []TimedMessage {
	out := []TimedMessage{}
	rest := timed
	if median := durationsOf(timed).MedianMs; len(timed) > slowSamples*2 {
		isSlow := func(m TimedMessage) bool { return m.DurationMs > median*3/2 }
		for _, m := range slow[:slowSamples] {
			if isSlow(m) {
				m.Slow = true
				out = append(out, m)
			}
		}
		// other slow ones would make the usual time look long too
		rest = slices.DeleteFunc(slices.Clone(timed), isSlow)
	}
	n := min(usualSamples, len(rest))
	for i := range n {
		out = append(out, rest[i*len(rest)/n])
	}
	return out
}

// StepTime is the time of one step of the flow (ID, the element of the
// model) over the messages read. The times are the step's own: what steps
// inside it took, such as those of a called process, counts for them. A step
// that ran several times in a message counts with the sum. AvgMs and Share
// (percent of the messages' time) are those of the usual messages, SlowMs and
// SlowShare those of the slow ones.
type StepTime struct {
	ID        string `json:"id"`
	Activity  string `json:"activity,omitempty"`
	Messages  int    `json:"messages"`
	Runs      int    `json:"runs"`
	Failed    int    `json:"failed"`
	AvgMs     int64  `json:"avgMs"`
	MaxMs     int64  `json:"maxMs"`
	Share     int    `json:"share"`
	SlowMs    int64  `json:"slowMs,omitempty"`
	SlowShare int    `json:"slowShare,omitempty"`
}

// FlowStepTimes are the steps of some messages of a flow, those with the
// largest share first. Read counts the messages asked for, WithSteps and
// SlowWithSteps those the tenant has steps of (it depends on the log level).
// RestMs is the average time of a message outside of every step.
type FlowStepTimes struct {
	Read          int        `json:"read"`
	WithSteps     int        `json:"withSteps"`
	SlowWithSteps int        `json:"slowWithSteps"`
	RestMs        int64      `json:"restMs"`
	Steps         []StepTime `json:"steps"`
}

// StepTimes reads the steps of messages, at least 2 requests for each.
func StepTimes(exe *httpclnt.HTTPExecuter, messages []TimedMessage) (*FlowStepTimes, error) {
	if len(messages) > maxSamples {
		return nil, output.Usagef("at most %d messages", maxSamples)
	}
	read := make([]*MessageSteps, len(messages))
	err := atOnce(len(messages), func(i int) (err error) {
		read[i], err = GetMessageSteps(exe, messages[i].MessageGuid)
		if err != nil && !httpclnt.IsAuthError(err) {
			read[i], err = nil, nil // deleted in the meantime, or too large: the others are enough
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	res := &FlowStepTimes{Read: len(messages), Steps: []StepTime{}}
	type sums struct {
		StepTime
		usual, slow   int64 // ms
		usualN, slowN int64 // messages
	}
	steps := map[string]*sums{}
	var order []string
	var whole, slowWhole, rest int64
	for i, m := range messages {
		if read[i] == nil || !slices.ContainsFunc(read[i].Runs, func(r MessageRunWithSteps) bool { return len(r.Steps) > 0 }) {
			continue
		}
		res.WithSteps++
		if m.Slow {
			res.SlowWithSteps++
			slowWhole += m.DurationMs
		} else {
			whole += m.DurationMs
		}
		own := map[string]int64{}
		covered := int64(0)
		for _, r := range read[i].Runs {
			times, inSteps := ownTimes(r.Steps)
			covered += inSteps
			for k, s := range r.Steps {
				id, _, _ := strings.Cut(cmp.Or(s.ModelStepID, s.StepID), "#") // SAP numbers some runs of a step: Step_1#2
				if steps[id] == nil {
					steps[id] = &sums{StepTime: StepTime{ID: id, Activity: s.Activity}}
					order = append(order, id)
				}
				steps[id].Runs++
				if s.Error != "" {
					steps[id].Failed++
				}
				own[id] += times[k]
			}
		}
		rest += max(m.DurationMs-covered, 0)
		for id, ms := range own {
			t := steps[id]
			t.Messages++
			t.MaxMs = max(t.MaxMs, ms)
			if m.Slow {
				t.slow, t.slowN = t.slow+ms, t.slowN+1
			} else {
				t.usual, t.usualN = t.usual+ms, t.usualN+1
			}
		}
	}
	share := func(part, all int64) int {
		if all == 0 {
			return 0
		}
		return int((part*100 + all/2) / all)
	}
	for _, id := range order {
		t := steps[id]
		t.AvgMs, t.SlowMs = t.usual/max(t.usualN, 1), t.slow/max(t.slowN, 1)
		t.Share, t.SlowShare = share(t.usual, whole), share(t.slow, slowWhole)
		res.Steps = append(res.Steps, t.StepTime)
	}
	if res.WithSteps > 0 {
		res.RestMs = rest / int64(res.WithSteps)
	}
	slices.SortStableFunc(res.Steps, func(a, b StepTime) int {
		return cmp.Or(cmp.Compare(max(b.Share, b.SlowShare), max(a.Share, a.SlowShare)), cmp.Compare(b.MaxMs, a.MaxMs))
	})
	return res, nil
}

type span struct{ from, to time.Time }

// length is the time covered by spans, in ms.
func length(spans []span) int64 {
	slices.SortFunc(spans, func(a, b span) int { return a.from.Compare(b.from) })
	var sum time.Duration
	var end time.Time
	for _, s := range spans {
		if s.from.Before(end) {
			s.from = end
		}
		if s.to.After(s.from) {
			sum += s.to.Sub(s.from)
			end = s.to
		}
	}
	return sum.Milliseconds()
}

// ownTimes gives the ms each step took itself, and the time covered by all
// together. A step lies inside another one when it began after it, ended
// before it, and is not in a branch that only ran at the same time.
func ownTimes(steps []cpi.MessageRunStep) ([]int64, int64) {
	own := make([]int64, len(steps))
	ended := func(s cpi.MessageRunStep) bool { return !s.Start.IsZero() && s.Stop.After(s.Start) }
	var all []span
	for i, s := range steps {
		if !ended(s) {
			continue
		}
		all = append(all, span{s.Start, s.Stop})
		var inside []span
		for k, x := range steps {
			within := !x.Start.Before(s.Start) && !x.Stop.After(s.Stop) && x.ChildCount > s.ChildCount
			// two branches that differ ran next to each other; one without an ID is the message's own way
			beside := s.BranchID != "" && x.BranchID != s.BranchID
			if k != i && ended(x) && within && !beside {
				inside = append(inside, span{x.Start, x.Stop})
			}
		}
		own[i] = s.Stop.Sub(s.Start).Milliseconds() - length(inside)
	}
	return own, length(all)
}
