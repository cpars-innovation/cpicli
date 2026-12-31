package cpi

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Attributes and elements both occur in the monitor's answers.
func TestParseComponentDetail(t *testing.T) {
	d, err := parseComponentDetail([]byte(`<r><endpointInformation><endpointInstances endpointUrl="https://x/http/a" endpointCategory="ENTRY_POINT"/></endpointInformation>` +
		`<endpointInformation><endpointInstances><endpointUrl>https://x/cxf/b</endpointUrl></endpointInstances></endpointInformation>` +
		`<logConfiguration><logLevel>INFO</logLevel><traceActive>true</traceActive><traceExpiresAt>2026-12-31T11:01:08.000Z</traceExpiresAt></logConfiguration></r>`))
	require.NoError(t, err)
	assert.Equal(t, []string{"https://x/http/a", "https://x/cxf/b"}, d.Endpoints)
	assert.Equal(t, "INFO", d.LogLevel)
	assert.Equal(t, 11, d.TraceUntil.Hour())

	d, err = parseComponentDetail([]byte(`<r><logConfiguration logLevel="INFO" traceActive="false"/></r>`))
	require.NoError(t, err)
	assert.Empty(t, d.Endpoints)
	assert.Equal(t, "INFO", d.LogLevel)
	assert.True(t, d.TraceUntil.IsZero())

	_, err = parseComponentDetail([]byte("signed out"))
	assert.Error(t, err)
}
