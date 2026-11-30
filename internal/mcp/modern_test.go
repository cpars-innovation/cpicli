package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/cpars-innovation/cpicli/internal/cpitest"
	"github.com/cpars-innovation/cpicli/internal/skills"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const modernMeta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"t","version":"1"}}`

// modern is a request of MCP 2026-07-28: params with the per-request _meta.
func modern(id int, method, params string) string {
	if params != "" {
		params = "," + params
	}
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":{%s%s}}`, id, method, modernMeta, params)
}

// A 2026-07-28 client needs no initialize: server/discover names the
// versions, the capabilities (with the Skills extension) and the
// instructions, and every result is complete, cacheable and names the
// server.
func TestModernDiscover(t *testing.T) {
	resp := session(t, cpitest.NewTenant(t, nil), t.TempDir(), modern(1, "server/discover", ""))
	require.Nil(t, resp["1"].Error)
	var d struct {
		ResultType        string                    `json:"resultType"`
		SupportedVersions []string                  `json:"supportedVersions"`
		Capabilities      map[string]map[string]any `json:"capabilities"`
		Instructions      string                    `json:"instructions"`
		TTL               *int                      `json:"ttlMs"`
		CacheScope        string                    `json:"cacheScope"`
		Meta              map[string]map[string]any `json:"_meta"`
	}
	require.NoError(t, json.Unmarshal(resp["1"].Result, &d))
	assert.Equal(t, "complete", d.ResultType)
	assert.Equal(t, []string{"2026-07-28"}, d.SupportedVersions)
	assert.Contains(t, d.Capabilities, "tools")
	assert.Contains(t, d.Capabilities, "resources", "the Skills extension needs resources")
	assert.Contains(t, d.Capabilities["extensions"], "io.modelcontextprotocol/skills")
	assert.Equal(t, Instructions, d.Instructions)
	require.NotNil(t, d.TTL)
	assert.Equal(t, "private", d.CacheScope)
	assert.Equal(t, "cpicli", d.Meta["io.modelcontextprotocol/serverInfo"]["name"])
}

// The _meta is checked on every modern request: an unknown version gets
// -32022 with the supported ones, a missing clientCapabilities -32602, and
// a request without the modern _meta is an older client's (initialize).
func TestModernRequestChecks(t *testing.T) {
	resp := session(t, cpitest.NewTenant(t, nil), t.TempDir(),
		`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2099-01-01","io.modelcontextprotocol/clientCapabilities":{}}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":7,"io.modelcontextprotocol/clientCapabilities":{}}}}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":9,"_meta":{"io.modelcontextprotocol/protocolVersion":"1999-01-01"}}}`,
		modern(4, "ping", ""),
		`{"jsonrpc":"2.0","id":5,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`,
		`{"jsonrpc":"2.0","id":6,"method":"initialize","params":{"protocolVersion":"2026-07-28"}}`,
	)
	require.NotNil(t, resp["1"].Error)
	assert.Equal(t, -32022, resp["1"].Error.Code)
	assert.Equal(t, map[string]any{"supported": []any{"2026-07-28"}, "requested": "2099-01-01"}, resp["1"].Error.Data)
	require.NotNil(t, resp["2"].Error)
	assert.Equal(t, codeInvalidParams, resp["2"].Error.Code)
	assert.Contains(t, resp["2"].Error.Message, "clientCapabilities")
	assert.Equal(t, codeInvalidParams, resp["3"].Error.Code)
	assert.NotContains(t, resp, "", "a notification gets no answer, not even an error")
	assert.Equal(t, codeMethodNotFound, resp["4"].Error.Code, "ping is gone in 2026-07-28")
	assert.Contains(t, string(resp["5"].Result), `"protocolVersion":"2025-11-25"`)
	assert.Contains(t, string(resp["6"].Result), `"protocolVersion":"2025-11-25"`, "initialize is the older protocol: its newest version")
}

// tools/list and tools/call work without initialize, with resultType; the
// tool list is the one an older client gets.
func TestModernTools(t *testing.T) {
	mock := cpitest.NewTenant(t, map[string]*cpitest.Artifact{"A": {Type: "Integration", DesignVersion: "1", Package: "P"}})
	mock.Packages = []cpitest.Package{{ID: "P"}}
	resp := session(t, mock, t.TempDir(),
		modern(1, "tools/list", ""),
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		modern(3, "tools/call", `"name":"list_packages","arguments":{}`),
		modern(4, "tools/call", `"name":"nope","arguments":{}`),
	)
	assert.Equal(t, listedNames(t, resp["2"]), listedNames(t, resp["1"]))
	assert.Contains(t, string(resp["1"].Result), `"resultType":"complete"`)
	assert.Contains(t, string(resp["1"].Result), `"cacheScope":"private"`)
	res := toolResult(t, resp["3"])
	assert.False(t, res.IsError)
	assert.Contains(t, res.Content[0].Text, `"P"`)
	assert.Contains(t, string(resp["3"].Result), `"resultType":"complete"`)
	assert.Equal(t, codeInvalidParams, resp["4"].Error.Code)
}

// In on-demand mode (the default) a modern client, which cannot be told
// that the list changed, gets every tool and the instructions for all of
// them; the server is not switched for an older client on the same stream.
func TestModernOnDemandListsEveryTool(t *testing.T) {
	mock := cpitest.NewTenant(t, nil)
	tools := Tools(Config{Exe: mock.Executer(), Root: t.TempDir(), PollInterval: time.Millisecond, MaxChecks: 3})
	srv := NewServer("cpicli", "test", "core instructions", tools)
	require.NoError(t, srv.UseOnDemandTools(nil, "all instructions"))
	resp := serve(t, srv,
		modern(1, "server/discover", ""),
		modern(2, "tools/list", ""),
		`{"jsonrpc":"2.0","id":3,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"other"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/list"}`,
	)
	assert.Contains(t, string(resp["1"].Result), `"instructions":"all instructions"`)
	all := listedNames(t, resp["2"])
	assert.Contains(t, all, "deploy")
	assert.NotContains(t, all, "enable_toolset")
	assert.Contains(t, string(resp["3"].Result), `"instructions":"core instructions"`)
	assert.Less(t, len(listedNames(t, resp["4"])), len(all), "the older client still starts with the core tools")
}

// With explicit dynamic toolsets a modern client is sent no
// tools/list_changed (it has no subscription), and its tool list is not
// cached, so listing again shows the enabled toolset.
func TestModernDynamicToolsets(t *testing.T) {
	srv := dynamicServer(t, ToolFilter{})
	resp := serve(t, srv,
		modern(1, "tools/list", ""),
		modern(2, "tools/call", `"name":"enable_toolset","arguments":{"toolsets":["security"]}`),
		modern(3, "tools/list", ""),
	)
	assert.NotContains(t, resp, "", "no notification without a subscription")
	assert.Contains(t, string(resp["1"].Result), `"ttlMs":0`)
	assert.NotContains(t, listedNames(t, resp["1"]), "list_keystore")
	assert.Contains(t, listedNames(t, resp["3"]), "list_keystore")
}

// The Skills extension (SEP-2640) lists every embedded skill under
// skill://<name>/SKILL.md with its frontmatter and a complete manifest:
// each file once, with the digest and size of what resources/read returns.
// The Claude Code plugin's allowed-tools are not served (other tool names).
func TestModernSkills(t *testing.T) {
	resp := session(t, cpitest.NewTenant(t, nil), t.TempDir(), modern(1, "skills/list", ""))
	require.Nil(t, resp["1"].Error)
	var list struct {
		ResultType string       `json:"resultType"`
		Skills     []skillEntry `json:"skills"`
		TTL        int          `json:"ttlMs"`
		CacheScope string       `json:"cacheScope"`
	}
	require.NoError(t, json.Unmarshal(resp["1"].Result, &list))
	assert.Equal(t, "complete", list.ResultType)
	assert.Equal(t, "public", list.CacheScope)
	require.Len(t, list.Skills, len(skills.List()))

	var msgs []string
	files := map[string]skillFile{}
	id := 100
	for _, sk := range list.Skills {
		name := sk.Frontmatter["name"]
		assert.Equal(t, "skill://"+fmt.Sprint(name)+"/SKILL.md", sk.URI, "the directory is the skill's name")
		assert.NotEmpty(t, sk.Frontmatter["description"])
		assert.NotContains(t, sk.Frontmatter, "allowed-tools")
		seen := map[string]bool{}
		for _, f := range sk.Resources {
			assert.False(t, seen[f.URI], "listed twice: %s", f.URI)
			seen[f.URI] = true
			assert.Regexp(t, `^sha256:[0-9a-f]{64}$`, f.Digest)
			id++
			files[fmt.Sprint(id)] = f
			msgs = append(msgs, modern(id, "resources/read", fmt.Sprintf(`"uri":%q`, f.URI)))
		}
		assert.True(t, seen[sk.URI], "the manifest includes SKILL.md")
	}
	msgs = append(msgs,
		modern(1, "skills/get", `"uri":"skill://cpi-build/SKILL.md"`),
		modern(2, "skills/get", `"uri":"skill://nope/SKILL.md"`),
		modern(3, "resources/read", `"uri":"skill://cpi-build/../cpi-test/SKILL.md"`),
		modern(4, "resources/read", `"uri":"skill://cpi-build/../../go.mod"`),
		modern(5, "skills/get", `"uri":"skill://cpi-build/sap-adapters.md"`),
		`{"jsonrpc":"2.0","id":6,"method":"resources/read","params":{"uri":"skill://nope/SKILL.md"}}`,
		modern(7, "resources/list", ""),
	)
	resp = session(t, cpitest.NewTenant(t, nil), t.TempDir(), msgs...)
	for id, f := range files {
		r := resp[id]
		require.Nil(t, r.Error, f.URI)
		var read struct {
			Contents []struct{ URI, Text string } `json:"contents"`
			TTL      int                          `json:"ttlMs"`
		}
		require.NoError(t, json.Unmarshal(r.Result, &read))
		require.Len(t, read.Contents, 1)
		sum := sha256.Sum256([]byte(read.Contents[0].Text))
		assert.Equal(t, f.Digest, "sha256:"+hex.EncodeToString(sum[:]), f.URI)
		assert.Equal(t, f.Size, len(read.Contents[0].Text), f.URI)
		assert.NotContains(t, read.Contents[0].Text, "allowed-tools:", f.URI)
	}
	assert.Contains(t, string(resp["1"].Result), `"uri":"skill://cpi-build/SKILL.md"`)
	for _, id := range []string{"2", "3", "4", "5"} {
		require.NotNil(t, resp[id].Error, id)
		assert.Equal(t, codeInvalidParams, resp[id].Error.Code, id)
	}
	assert.Equal(t, codeResourceNotFound, resp["6"].Error.Code, "an older client keeps its code")
	list7 := string(resp["7"].Result)
	assert.Contains(t, list7, `"uri":"skill://cpi-plan/SKILL.md"`)
	assert.NotContains(t, list7, "cpictl://skills/")
	assert.True(t, strings.Contains(list7, "cpictl://workflows"))
}
