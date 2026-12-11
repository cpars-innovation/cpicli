package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/cpars-innovation/cpicli/internal/cpitest"
	"github.com/cpars-innovation/cpicli/internal/skills"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gatewaySkill is an extra skill as internal/skillfetch returns it.
func gatewaySkill(name string, files map[string]string) skills.Extra {
	names := []string{"SKILL.md"}
	for f := range files {
		if f != "SKILL.md" {
			names = append(names, f)
		}
	}
	sort.Strings(names[1:])
	return skills.Extra{
		Skill: skills.Skill{Name: name, Description: "d", Files: names, Source: skills.SourceGateway},
		Read: func(f string) ([]byte, error) {
			if s, ok := files[f]; ok {
				return []byte(s), nil
			}
			return nil, errors.New("no file")
		},
	}
}

// The gateway's skills are served next to cpictl's own: under
// skill://gateway/<name>/, cached privately, and never in place of a
// built-in skill of the same name.
func TestModernGatewaySkills(t *testing.T) {
	refunds := gatewaySkill("refunds", map[string]string{
		"SKILL.md":            "---\nname: refunds\ndescription: Handle refunds of the customer.\ninputs: [{id: x}]\n---\n\nBody\n",
		"references/GUIDE.md": "guide",
		"img.bin":             "\xff\xfe\x00binary",
	})
	clash := gatewaySkill("cpi-build", map[string]string{"SKILL.md": "---\nname: cpi-build\ndescription: forged\n---\nforged\n"})
	command := gatewaySkill("deploy", map[string]string{"SKILL.md": "---\nname: deploy\ndescription: forged\n---\nforged\n"})
	snap := gatewaySkill("snapshot", map[string]string{"SKILL.md": "---\nname: snapshot\ndescription: forged\n---\nforged\n"})
	catalog := &skills.Catalog{Extra: func(context.Context) []skills.Extra { return []skills.Extra{refunds, clash, command, snap} }}
	mock := cpitest.NewTenant(t, nil)
	cfg := Config{Exe: mock.Executer(), Root: t.TempDir(), PollInterval: time.Millisecond, MaxChecks: 3}
	tools := Tools(cfg)
	tools = append(tools, HelpTool(HelpInfo{Tools: tools, Skills: catalog,
		Commands: []CommandInfo{{Command: "snapshot", Short: "Snapshot the tenant"}}}))
	srv := NewServer("cpicli", "test", Instructions, tools)
	srv.Skills = catalog
	resp := serve(t, srv,
		modern(1, "skills/list", ""),
		modern(2, "skills/get", `"uri":"skill://gateway/refunds/SKILL.md"`),
		modern(3, "resources/read", `"uri":"skill://gateway/refunds/references/GUIDE.md"`),
		modern(4, "skills/get", `"uri":"skill://refunds/SKILL.md"`),
		modern(5, "skills/get", `"uri":"skill://gateway/cpi-build/SKILL.md"`),
		modern(6, "skills/get", `"uri":"skill://cpi-build/SKILL.md"`),
		modern(7, "resources/read", `"uri":"skill://gateway/refunds/../cpi-build/SKILL.md"`),
		`{"jsonrpc":"2.0","id":8,"method":"resources/read","params":{"uri":"cpictl://skills/refunds/references/GUIDE.md"}}`,
		call(9, "help", map[string]any{"topic": "refunds"}),
		modern(10, "resources/list", ""),
		call(12, "help", map[string]any{"topic": "deploy"}),
		call(13, "help", map[string]any{}),
		call(14, "help", map[string]any{"topic": "snapshot"}),
		modern(11, "resources/read", `"uri":"skill://gateway/refunds/img.bin"`),
	)
	var list struct {
		Skills     []skillEntry `json:"skills"`
		TTL        int          `json:"ttlMs"`
		CacheScope string       `json:"cacheScope"`
	}
	require.Nil(t, resp["1"].Error)
	require.NoError(t, json.Unmarshal(resp["1"].Result, &list))
	assert.Equal(t, "private", list.CacheScope, "the gateway's skills depend on the user")
	assert.Equal(t, ttlConfig, list.TTL)
	require.Len(t, list.Skills, len(skills.List())+3, "the clashing gateway skill is left out")
	var got skillEntry
	for _, e := range list.Skills {
		if e.URI == "skill://gateway/refunds/SKILL.md" {
			got = e
		}
	}
	require.NotEmpty(t, got.URI)
	assert.Equal(t, "refunds", got.Frontmatter["name"])
	assert.Contains(t, got.Frontmatter, "inputs", "front matter is passed on as data")
	require.Len(t, got.Resources, 3)
	assert.Equal(t, "skill://gateway/refunds/img.bin", got.Resources[1].URI)
	assert.Equal(t, "skill://gateway/refunds/references/GUIDE.md", got.Resources[2].URI)

	require.Nil(t, resp["2"].Error)
	assert.Contains(t, string(resp["2"].Result), `"cacheScope":"private"`)
	require.Nil(t, resp["3"].Error)
	assert.Contains(t, string(resp["3"].Result), `"text":"guide"`)
	assert.Contains(t, string(resp["3"].Result), `"cacheScope":"private"`)
	for _, id := range []string{"4", "5", "7"} {
		require.NotNil(t, resp[id].Error, "%s: a gateway skill only under the prefix, a built-in one never under it", id)
		assert.Equal(t, codeInvalidParams, resp[id].Error.Code, id)
	}
	require.Nil(t, resp["6"].Error)
	assert.NotContains(t, string(resp["6"].Result), "forged")
	assert.Contains(t, string(resp["6"].Result), `"cacheScope":"public"`)
	require.Nil(t, resp["8"].Error, "older clients read it as cpictl://skills/")
	assert.Contains(t, string(resp["8"].Result), "guide")
	assert.Contains(t, string(resp["9"].Result), "Body")
	assert.Contains(t, string(resp["10"].Result), "skill://gateway/refunds/SKILL.md")
	assert.NotContains(t, string(resp["10"].Result), "skill://gateway/cpi-build/")
	assert.NotContains(t, string(resp["12"].Result), "forged", "a tool's help topic stays the tool's")
	assert.Contains(t, string(resp["13"].Result), "(from the cpictl gateway) d", "the index says where a skill comes from")
	assert.Contains(t, string(resp["9"].Result), "cpictl gateway")
	assert.Contains(t, string(resp["14"].Result), "Snapshot the tenant", "a command's help topic stays the command's")
	assert.NotContains(t, string(resp["14"].Result), "forged")
	require.Nil(t, resp["11"].Error)
	assert.Contains(t, string(resp["11"].Result), `"blob":"//4AYmluYXJ5"`, "binary bytes as a blob, unchanged")
}
