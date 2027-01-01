package ops

import (
	"testing"

	"github.com/cpars-innovation/cpicli/internal/cpitest"
	"github.com/cpars-innovation/cpicli/internal/exitcode"
	"github.com/cpars-innovation/cpicli/internal/output"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFindMessagesByID(t *testing.T) {
	mock, _ := busyTenant(t)
	for text, want := range map[string]map[string][]string{
		"m7":                                  {"m7": {MatchMessageID}},
		" c2 ":                                {"m4": {MatchCorrelationID}, "m5": {MatchCorrelationID}},
		"order/93":                            {"m93": {MatchApplicationID}},
		"SAP_ApplicationID = order/93":        {"m93": {MatchApplicationID}},
		"SAP_MplCorrelationId=c2":             {"m4": {MatchCorrelationID}, "m5": {MatchCorrelationID}},
		"SAP_MplCorrelationId=m7":             {},
		"SAP_MessageProcessingLogID=m7":       {"m7": {MatchMessageID}},
		"nothing":                             {},
		"c2 and m4":                           {"m4": {MatchCorrelationID, MatchMessageID}},
		"c2 AND SAP_ApplicationID = order/93": {},
		"m7 or c2 and m4":                     {"m7": {MatchMessageID}, "m4": {MatchCorrelationID, MatchMessageID}},
		"c2 or m4":                            {"m4": {MatchCorrelationID, MatchMessageID}, "m5": {MatchCorrelationID}},
		"\"m7\"":                              {"m7": {MatchMessageID}},
		"\"m7 or c2\"":                        {},
		"SAP_ApplicationID = \"order/93\" or none": {"m93": {MatchApplicationID}},
	} {
		res, err := FindMessages(mock.Executer(), text, nil)
		require.NoError(t, err, text)
		got := map[string][]string{}
		for _, m := range res.Messages {
			got[m.MessageGuid] = m.MatchedBy
		}
		assert.Equal(t, want, got, text)
	}
	for _, text := range []string{" ", "", "a =", "and", "m7 and ", "or m7", "a and b and c and d and e and f"} {
		_, err := FindMessages(mock.Executer(), text, nil)
		if text == "a =" { // no value: the text itself is searched
			assert.NoError(t, err)
			continue
		}
		assert.Equal(t, exitcode.Usage, output.ExitCode(err), text)
	}
	_, err := FindMessages(mock.Executer(), "x", []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"})
	assert.Equal(t, exitcode.Usage, output.ExitCode(err))
}

func TestFindMessagesByHeader(t *testing.T) {
	mock := cpitest.NewTenant(t, nil)
	mock.FilterMessageLogs = true
	mock.MessageLogSteps = [][]cpitest.MessageLog{pathLogs()}

	res, err := FindMessages(mock.Executer(), "4711", []string{"OrderNo", "trace-id", " OrderNo ", ""})
	require.NoError(t, err)
	require.Len(t, res.Messages, 2)
	assert.Equal(t, "B1", res.Messages[0].MessageGuid, "newest first")
	assert.Contains(t, res.Messages[0].MatchedBy, "OrderNo")
	assert.Equal(t, []string{MatchMessageID, MatchCorrelationID, MatchApplicationID, "OrderNo", "trace-id"}, res.Searched)

	// a header by name needs no list, and nothing else is asked
	before := len(mock.Requests())
	res, err = FindMessages(mock.Executer(), "OrderNo = 4711", []string{"trace-id"})
	require.NoError(t, err)
	assert.Len(t, res.Messages, 2)
	assert.Equal(t, []string{"OrderNo"}, res.Searched)
	assert.Len(t, mock.Requests(), before+1)

	// the IDs are still found on a tenant that cannot search headers
	mock.NoCustomHeaderSearch = true
	res, err = FindMessages(mock.Executer(), "B1", []string{"OrderNo"})
	require.NoError(t, err)
	assert.Equal(t, []string{"OrderNo"}, res.NotSearched)
	assert.NotContains(t, res.Searched, "OrderNo")
	require.Len(t, res.Messages, 1)
	assert.Equal(t, []string{MatchMessageID}, res.Messages[0].MatchedBy)
}
