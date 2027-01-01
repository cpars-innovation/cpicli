package ops

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cpars-innovation/cpicli/internal/output"
	"github.com/cpars-innovation/cpicli/pkg/cpi"
	"github.com/cpars-innovation/cpicli/pkg/httpclnt"
)

// FailedStatuses are the message statuses that carry an error.
func FailedStatuses() []string { return slices.Clone(errorMessageStatuses) }

// MessageOverviewQuery selects the messages of an overview.
type MessageOverviewQuery struct {
	Since, Until time.Time
	// ArtifactID narrows it to one flow (empty: the whole tenant).
	ArtifactID string
	// Previous also counts the window of the same length before Since.
	Previous bool
	// Buckets splits the window into equal parts (0: 24).
	Buckets int
	// MaxMessages and MaxFailures cap the messages and the failed messages
	// read (0: 1000 and 400), ErrorSamples the error texts (0: 30).
	MaxMessages, MaxFailures, ErrorSamples int
}

// TrafficBucket is the traffic of one part of the window.
type TrafficBucket struct {
	Start  time.Time `json:"start"`
	Total  int       `json:"total"`
	Failed int       `json:"failed"`
}

// FlowTraffic is the traffic of one flow among the messages read.
type FlowTraffic struct {
	Artifact      string     `json:"artifact"`
	Name          string     `json:"name,omitempty"`
	Package       string     `json:"package,omitempty"`
	Total         int        `json:"total"`
	Failed        int        `json:"failed"`
	AvgDurationMs int64      `json:"avgDurationMs"`
	MaxDurationMs int64      `json:"maxDurationMs"`
	Last          *time.Time `json:"last,omitempty"`
}

// FlowFailures are the failures of one flow. Failed counts the failures
// read, Sampled those of which the error text was read, newest first.
type FlowFailures struct {
	Artifact string          `json:"artifact"`
	Name     string          `json:"name,omitempty"`
	Package  string          `json:"package,omitempty"`
	Failed   int             `json:"failed"`
	Sampled  int             `json:"sampled"`
	Last     *time.Time      `json:"last,omitempty"`
	Reasons  []FailureReason `json:"reasons"`
}

// FailureReason is an error text without what differs between messages
// (NormalizeError). MessageGuid is the newest of the sampled messages.
type FailureReason struct {
	Text        string     `json:"text"`
	Count       int        `json:"count"`
	MessageGuid string     `json:"messageGuid"`
	Last        *time.Time `json:"last,omitempty"`
}

// TrafficCount is the number of messages in a window.
type TrafficCount struct {
	Total  int `json:"total"`
	Failed int `json:"failed"`
}

// MessageOverview is the traffic of the tenant, or of one flow, in a time window. Total,
// Failed and Buckets are the tenant's own counts, however many messages there
// are; Flows covers the Read newest messages, Failures the FailuresRead newest
// failed ones.
type MessageOverview struct {
	Since          time.Time       `json:"since"`
	Until          time.Time       `json:"until"`
	Total          int             `json:"total"`
	Failed         int             `json:"failed"`
	Previous       *TrafficCount   `json:"previous,omitempty"`
	FailedStatuses []string        `json:"failedStatuses"`
	Read           int             `json:"read"`
	FailuresRead   int             `json:"failuresRead"`
	BucketSeconds  int64           `json:"bucketSeconds"`
	Buckets        []TrafficBucket `json:"buckets"`
	Flows          []FlowTraffic   `json:"flows"`
	Failures       []FlowFailures  `json:"failures"`
}

// atOnce calls f(0..n-1), at most scanConcurrency at a time, and returns the
// first error.
func atOnce(n int, f func(int) error) error {
	errs := make([]error, n)
	sem := make(chan struct{}, scanConcurrency)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			errs[i] = f(i)
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// newestLogs reads at most limit messages of q, newest first, and returns the
// number the tenant has.
func newestLogs(exe *httpclnt.HTTPExecuter, q cpi.MessageLogQuery, limit int) ([]cpi.MessageLog, int, error) {
	mpl := cpi.NewMessageLogs(exe)
	q.Top = min(MaxMessageLogs, limit)
	first, total, err := mpl.Query(q)
	if err != nil {
		return nil, 0, err
	}
	pages := make([][]cpi.MessageLog, (min(total, limit)+q.Top-1)/q.Top)
	if len(pages) == 0 {
		return nil, total, nil
	}
	pages[0] = first
	err = atOnce(len(pages)-1, func(i int) error {
		next := q
		next.Skip = (i + 1) * q.Top
		page, _, err := mpl.Query(next)
		pages[i+1] = page
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	// a message that ended meanwhile can be on two pages
	seen := map[string]bool{}
	var logs []cpi.MessageLog
	for _, page := range pages {
		for _, l := range page {
			if !seen[l.MessageGuid] && len(logs) < limit {
				seen[l.MessageGuid] = true
				logs = append(logs, l)
			}
		}
	}
	return logs, total, nil
}

// OverviewMessages counts the messages of the tenant in a time window and
// reads the newest ones for the numbers per flow and the reasons of failures.
// The effort has an upper limit whatever the traffic: about 2 requests per
// bucket, MaxMessages and MaxFailures by 200, and ErrorSamples. In a bucket of
// a window that was not read completely, a message that runs across its end
// counts in both.
func OverviewMessages(exe *httpclnt.HTTPExecuter, q MessageOverviewQuery) (*MessageOverview, error) {
	if q.Until.IsZero() {
		q.Until = time.Now()
	}
	if q.Since.IsZero() || !q.Since.Before(q.Until) {
		return nil, output.Usagef("since must be before until")
	}
	for _, v := range []struct {
		p   *int
		def int
	}{{&q.Buckets, 24}, {&q.MaxMessages, 1000}, {&q.MaxFailures, 400}, {&q.ErrorSamples, 30}} {
		if *v.p <= 0 {
			*v.p = v.def
		}
	}
	window := cpi.MessageLogQuery{ArtifactID: q.ArtifactID, Since: q.Since, Until: q.Until}
	bad := window
	bad.Statuses = errorMessageStatuses
	logs, total, err := newestLogs(exe, window, q.MaxMessages)
	if err != nil {
		return nil, err
	}
	failures, failed, err := newestLogs(exe, bad, q.MaxFailures)
	if err != nil {
		return nil, err
	}
	size := q.Until.Sub(q.Since) / time.Duration(q.Buckets)
	res := &MessageOverview{Since: q.Since, Until: q.Until, Total: total, Failed: failed, FailedStatuses: FailedStatuses(), Read: len(logs), FailuresRead: len(failures),
		BucketSeconds: int64(size.Seconds()), Buckets: make([]TrafficBucket, q.Buckets), Flows: flowTraffic(logs), Failures: []FlowFailures{}}
	for i := range res.Buckets {
		res.Buckets[i].Start = q.Since.Add(time.Duration(i) * size)
	}
	fill := func(logs []cpi.MessageLog, all bool, part cpi.MessageLogQuery, count func(*TrafficBucket) *int) error {
		if all {
			for _, l := range logs {
				*count(&res.Buckets[min(max(int(l.LogStart.Sub(q.Since)/size), 0), q.Buckets-1)])++
			}
			return nil
		}
		return atOnce(q.Buckets, func(i int) error {
			p := part
			p.Since, p.Top = res.Buckets[i].Start, 1
			p.Until = p.Since.Add(size - time.Millisecond)
			_, n, err := cpi.NewMessageLogs(exe).Query(p)
			*count(&res.Buckets[i]) = n
			return err
		})
	}
	if err := fill(logs, total <= len(logs), window, func(b *TrafficBucket) *int { return &b.Total }); err != nil {
		return nil, err
	}
	if err := fill(failures, failed <= len(failures), bad, func(b *TrafficBucket) *int { return &b.Failed }); err != nil {
		return nil, err
	}
	if q.Previous {
		counts := make([]int, 2)
		if err := atOnce(len(counts), func(i int) (err error) {
			p := []cpi.MessageLogQuery{window, bad}[i]
			p.Since, p.Until, p.Top = q.Since.Add(-q.Until.Sub(q.Since)), q.Since.Add(-time.Millisecond), 1
			_, counts[i], err = cpi.NewMessageLogs(exe).Query(p)
			return err
		}); err != nil {
			return nil, err
		}
		res.Previous = &TrafficCount{Total: counts[0], Failed: counts[1]}
	}
	res.Failures, err = failureReasons(exe, failures, q.ErrorSamples)
	return res, err
}

func timeOf(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// flowTraffic is the traffic per flow, the busiest first; logs are newest first.
func flowTraffic(logs []cpi.MessageLog) []FlowTraffic {
	at := map[string]int{}
	out := []FlowTraffic{}
	var spent, ended []int64
	for _, l := range logs {
		i, ok := at[l.ArtifactId]
		if !ok {
			i = len(out)
			at[l.ArtifactId] = i
			out, spent, ended = append(out, FlowTraffic{Artifact: l.ArtifactId, Name: l.ArtifactName, Package: l.PackageId, Last: timeOf(l.LogStart)}), append(spent, 0), append(ended, 0)
		}
		f := &out[i]
		f.Total++
		if failedStatus(l.Status) {
			f.Failed++
		}
		if !l.LogStart.IsZero() && !l.LogEnd.IsZero() {
			d := l.LogEnd.Sub(l.LogStart).Milliseconds()
			spent[i] += d
			ended[i]++
			f.MaxDurationMs = max(f.MaxDurationMs, d)
		}
	}
	for i := range out {
		if ended[i] > 0 {
			out[i].AvgDurationMs = spent[i] / ended[i]
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Total > out[j].Total })
	return out
}

// failureReasons groups failed messages (newest first) by flow and error
// text. The samples go around the flows, so that a flow with many failures
// does not hide the others.
func failureReasons(exe *httpclnt.HTTPExecuter, logs []cpi.MessageLog, samples int) ([]FlowFailures, error) {
	byFlow := map[string][]cpi.MessageLog{}
	var flows []string
	for _, l := range logs {
		if byFlow[l.ArtifactId] == nil {
			flows = append(flows, l.ArtifactId)
		}
		byFlow[l.ArtifactId] = append(byFlow[l.ArtifactId], l)
	}
	var chosen []cpi.MessageLog
	for i := 0; len(chosen) < min(samples, len(logs)); i++ {
		for _, f := range flows {
			if i < len(byFlow[f]) && len(chosen) < samples {
				chosen = append(chosen, byFlow[f][i])
			}
		}
	}
	texts := make([]string, len(chosen))
	mpl := cpi.NewMessageLogs(exe)
	err := atOnce(len(chosen), func(i int) (err error) {
		texts[i], err = mpl.ErrorText(chosen[i].MessageGuid)
		if err != nil && !httpclnt.IsAuthError(err) {
			err = nil // one text less is no reason to show nothing
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]FlowFailures, 0, len(flows))
	for _, id := range flows {
		newest := byFlow[id][0]
		f := FlowFailures{Artifact: id, Name: newest.ArtifactName, Package: newest.PackageId, Failed: len(byFlow[id]), Last: timeOf(newest.LogStart), Reasons: []FailureReason{}}
		for i, l := range chosen {
			if l.ArtifactId != id {
				continue
			}
			f.Sampled++
			text, cut := truncate(NormalizeError(texts[i]), 500)
			if cut {
				text = strings.ToValidUTF8(text, "") + "…"
			}
			if k := slices.IndexFunc(f.Reasons, func(r FailureReason) bool { return r.Text == text }); k >= 0 {
				f.Reasons[k].Count++
			} else {
				f.Reasons = append(f.Reasons, FailureReason{Text: text, Count: 1, MessageGuid: l.MessageGuid, Last: timeOf(l.LogStart)})
			}
		}
		sort.SliceStable(f.Reasons, func(i, j int) bool { return f.Reasons[i].Count > f.Reasons[j].Count })
		out = append(out, f)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Failed > out[j].Failed })
	return out, nil
}

var reMessageGUID = regexp.MustCompile("^[A-Za-z0-9_-]+$")

// MessagesOfID returns the messages an ID belongs to, newest first: the
// message with that ID, and those with it as correlation or application
// message ID (at most MaxMessageLogs each).
func MessagesOfID(exe *httpclnt.HTTPExecuter, id string) (*MessageLogList, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, output.Usagef("an ID is required")
	}
	mpl := cpi.NewMessageLogs(exe)
	found := make([][]cpi.MessageLog, 3)
	err := atOnce(len(found), func(i int) (err error) {
		switch i {
		case 0:
			if !reMessageGUID.MatchString(id) {
				return nil
			}
			l, err := mpl.Get(id)
			if l != nil {
				found[i] = []cpi.MessageLog{*l}
			}
			return err
		case 1:
			found[i], _, err = mpl.Query(cpi.MessageLogQuery{CorrelationID: id, Top: MaxMessageLogs})
		default:
			found[i], _, err = mpl.Query(cpi.MessageLogQuery{ApplicationMessageID: id, Top: MaxMessageLogs})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	res := &MessageLogList{Logs: []MessageLog{}}
	for _, l := range slices.Concat(found...) {
		if !slices.ContainsFunc(res.Logs, func(m MessageLog) bool { return m.MessageGuid == l.MessageGuid }) {
			res.Logs = append(res.Logs, toMessageLog(l))
		}
	}
	sort.SliceStable(res.Logs, func(i, j int) bool { return logEnd(res.Logs[i]).After(logEnd(res.Logs[j])) })
	res.Total = len(res.Logs)
	return res, nil
}
