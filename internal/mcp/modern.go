package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/cpars-innovation/cpicli/internal/skills"
	"gopkg.in/yaml.v3"
)

// MCP 2026-07-28 ("modern") has no initialize handshake and no session:
// every request carries the protocol version and the client's capabilities
// in its _meta, and the server answers each request on its own. The server
// speaks both eras on the same stdio stream: a request with the modern
// _meta is served statelessly, initialize selects the older protocol for
// the clients that use it (the spec's dual-era server).

// ModernProtocolVersions are the stateless MCP revisions, newest first.
var ModernProtocolVersions = []string{"2026-07-28"}

// _meta keys of the modern protocol.
const (
	metaProtocolVersion    = "io.modelcontextprotocol/protocolVersion"
	metaClientCapabilities = "io.modelcontextprotocol/clientCapabilities"
	metaServerInfo         = "io.modelcontextprotocol/serverInfo"
	// skillsExtension is the Skills extension (SEP-2640): skills/list,
	// skills/get and the skill files over resources/read.
	skillsExtension = "io.modelcontextprotocol/skills"
)

// Error codes of the modern protocol.
const codeUnsupportedProtocolVersion = -32022

// Caching hints (ttlMs, cacheScope) of modern results. Skills are part of
// the binary and the same for every user; tool lists, instructions and the
// server's own resources depend on its configuration and the root.
const (
	ttlStatic = 3_600_000
	ttlConfig = 300_000
)

// modernRequest checks the _meta of a request. modern is false for a
// request without the modern protocol version (an older client, which uses
// initialize); rpcErr is set for a modern request the server cannot serve.
func modernRequest(params json.RawMessage) (modern bool, rpcErr *rpcError) {
	var obj map[string]json.RawMessage
	if len(params) == 0 || json.Unmarshal(params, &obj) != nil {
		return false, nil
	}
	var meta map[string]json.RawMessage
	if m, ok := obj["_meta"]; ok && json.Unmarshal(m, &meta) != nil {
		// _meta is an object in every era (null: none)
		return true, &rpcError{Code: codeInvalidParams, Message: "_meta must be an object"}
	}
	raw, ok := meta[metaProtocolVersion]
	if !ok {
		return false, nil
	}
	var version string
	if json.Unmarshal(raw, &version) != nil || version == "" {
		return true, &rpcError{Code: codeInvalidParams, Message: "_meta " + metaProtocolVersion + " must be a protocol version string"}
	}
	if !slices.Contains(ModernProtocolVersions, version) {
		return true, &rpcError{Code: codeUnsupportedProtocolVersion, Message: "Unsupported protocol version",
			Data: map[string]any{"supported": ModernProtocolVersions, "requested": version}}
	}
	var caps map[string]json.RawMessage
	if c, ok := meta[metaClientCapabilities]; !ok || json.Unmarshal(c, &caps) != nil || caps == nil {
		return true, &rpcError{Code: codeInvalidParams, Message: "_meta " + metaClientCapabilities + " is required (an object)"}
	}
	return true, nil
}

// dispatchModern serves a request of the modern protocol.
func (s *Server) dispatchModern(ctx context.Context, req request, isNotification bool, wg *sync.WaitGroup) {
	switch req.Method {
	case "server/discover":
		s.reply(req.ID, s.complete(map[string]any{
			"supportedVersions": ModernProtocolVersions,
			"capabilities": map[string]any{
				"tools":      map[string]any{},
				"resources":  map[string]any{},
				"extensions": map[string]any{skillsExtension: map[string]any{}},
			},
			"instructions": s.modernInstructions(),
		}, ttlConfig, "private"), nil)
	case "tools/list":
		// tools/list_changed needs a subscription the server does not
		// offer: with dynamic toolsets the list is not cached, so the
		// client sees the tools enable_toolset adds when it lists again
		ttl := ttlConfig
		if s.dynamic != nil && s.dynamic.allInstructions == "" {
			ttl = 0
		}
		s.reply(req.ID, s.complete(map[string]any{"tools": summarized(s.offered(s.modernAllTools()))}, ttl, "private"), nil)
	case "resources/list":
		s.reply(req.ID, s.complete(map[string]any{"resources": s.listResourcesModern(ctx)}, 0, "private"), nil)
	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		_ = json.Unmarshal(req.Params, &p)
		result, rpcErr := s.readResource(ctx, req.Params)
		if rpcErr != nil {
			if rpcErr.Code == codeResourceNotFound {
				rpcErr.Code = codeInvalidParams // the modern code of an unknown resource
			}
			s.reply(req.ID, nil, rpcErr)
			return
		}
		ttl, scope := 0, "private"
		if strings.HasPrefix(p.URI, skillScheme) {
			ttl, scope = s.skillCaching(strings.HasPrefix(p.URI, skillScheme+gatewayPrefix))
		}
		s.reply(req.ID, s.complete(result.(map[string]any), ttl, scope), nil)
	case "skills/list":
		list := []skillEntry{}
		gateway := false
		for _, sk := range s.Skills.List(ctx) {
			e, err := s.skillEntryOf(ctx, sk)
			if err != nil {
				if sk.Source != "" {
					continue // a gateway skill that cannot be read now is left out
				}
				s.reply(req.ID, nil, &rpcError{Code: codeInternalError, Message: err.Error()})
				return
			}
			gateway = gateway || sk.Source != ""
			list = append(list, e)
		}
		ttl, scope := s.skillCaching(gateway || s.Skills.HasExtra())
		s.reply(req.ID, s.complete(map[string]any{"skills": list}, ttl, scope), nil)
	case "skills/get":
		var p struct {
			URI string `json:"uri"`
		}
		_ = json.Unmarshal(req.Params, &p)
		sk, file, ok := s.skillOfURI(ctx, p.URI)
		if !ok || file != "SKILL.md" {
			s.reply(req.ID, nil, &rpcError{Code: codeInvalidParams, Message: "No skill is served at " + p.URI})
			return
		}
		e, err := s.skillEntryOf(ctx, sk)
		if err != nil {
			s.reply(req.ID, nil, &rpcError{Code: codeInternalError, Message: err.Error()})
			return
		}
		ttl, scope := s.skillCaching(sk.Source != "")
		s.reply(req.ID, s.complete(map[string]any{"skill": e}, ttl, scope), nil)
	case "tools/call":
		var p struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(req.Params, &p)
		if s.modernAllTools() && (p.Name == "list_toolsets" || p.Name == "enable_toolset") {
			// every tool is listed already; enabling a toolset would only
			// change what an older client on this stream is listed
			s.reply(req.ID, nil, &rpcError{Code: codeInvalidParams, Message: "unknown tool: " + p.Name + " (every tool is listed)"})
			return
		}
		s.startCall(ctx, req, true, wg, func(v any) any {
			if m, ok := v.(map[string]any); ok {
				return s.complete(m, -1, "")
			}
			return v
		})
	case "notifications/cancelled":
		s.cancelCall(req.Params, true)
	default:
		if !isNotification {
			s.reply(req.ID, nil, &rpcError{Code: codeMethodNotFound, Message: "method not found: " + req.Method})
		}
	}
}

// complete marks a modern result as complete, names the server and, with
// ttl >= 0, adds the caching hints.
func (s *Server) complete(result map[string]any, ttl int, scope string) map[string]any {
	result["resultType"] = "complete"
	if ttl >= 0 {
		result["ttlMs"], result["cacheScope"] = ttl, scope
	}
	result["_meta"] = map[string]any{metaServerInfo: map[string]any{"name": s.Name, "version": s.Version}}
	return result
}

// modernAllTools: a modern client cannot be told that the tool list
// changed, so in on-demand mode (the default) it gets every tool and the
// instructions for all of them, as a client that loads tool schemas
// itself. Explicit dynamic toolsets stay (the tool list is not cached).
func (s *Server) modernAllTools() bool {
	return s.dynamic != nil && s.dynamic.allInstructions != ""
}

func (s *Server) modernInstructions() string {
	if s.modernAllTools() {
		return s.dynamic.allInstructions
	}
	return s.Instructions
}

// Skills extension: each skill is a directory under skill://<name>/ with its
// SKILL.md at skill://<name>/SKILL.md; a skill of the cpictl gateway is
// under skill://gateway/<name>/ (the spec allows a prefix before the name).
const (
	skillScheme   = "skill://"
	gatewayPrefix = "gateway/"
)

func skillURI(sk skills.Skill, file string) string {
	if sk.Source == skills.SourceGateway {
		return skillScheme + gatewayPrefix + sk.Name + "/" + file
	}
	return skillScheme + sk.Name + "/" + file
}

// parseSkillURI splits skill://[gateway/]<name>/<file>; file may name a
// reference file in a subfolder.
func parseSkillURI(uri string) (name, file string, gateway, ok bool) {
	rest, ok := strings.CutPrefix(uri, skillScheme)
	if !ok {
		return "", "", false, false
	}
	rest, gateway = strings.CutPrefix(rest, gatewayPrefix)
	name, file, ok = strings.Cut(rest, "/")
	return name, file, gateway, ok && name != "" && file != ""
}

// skillOfURI returns the skill a skill:// URI names, with the file: a
// gateway skill only under the gateway prefix, a built-in one only without.
func (s *Server) skillOfURI(ctx context.Context, uri string) (skills.Skill, string, bool) {
	name, file, gateway, ok := parseSkillURI(uri)
	if !ok {
		return skills.Skill{}, "", false
	}
	sk, found := s.Skills.Find(ctx, name)
	if !found || (sk.Source == skills.SourceGateway) != gateway || !slices.Contains(sk.Files, file) {
		return skills.Skill{}, "", false
	}
	return sk, file, true
}

// skillCaching: the built-in skills are part of the binary and the same
// for everyone; the gateway's depend on the user and change without a
// release.
func (s *Server) skillCaching(gateway bool) (int, string) {
	if gateway {
		return ttlConfig, "private"
	}
	return ttlStatic, "public"
}

type skillFile struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}

type skillEntry struct {
	URI         string         `json:"uri"`
	Frontmatter map[string]any `json:"frontmatter"`
	Resources   []skillFile    `json:"resources"`
}

// skillEntryOf describes a skill: its frontmatter and every file with the
// digest and size of the bytes resources/read returns.
func (s *Server) skillEntryOf(ctx context.Context, sk skills.Skill) (skillEntry, error) {
	e := skillEntry{URI: skillURI(sk, "SKILL.md"), Resources: []skillFile{}}
	for _, f := range sk.Files {
		data, err := s.Skills.Served(ctx, sk.Name, f)
		if err != nil {
			return e, err
		}
		sum := sha256.Sum256(data)
		e.Resources = append(e.Resources, skillFile{URI: skillURI(sk, f), Digest: "sha256:" + hex.EncodeToString(sum[:]), Size: len(data)})
		if f == "SKILL.md" {
			if e.Frontmatter, err = frontmatterOf(data); err != nil {
				return e, err
			}
		}
	}
	return e, nil
}

// frontmatterOf returns the YAML frontmatter of a SKILL.md as an object.
func frontmatterOf(data []byte) (map[string]any, error) {
	rest, ok := bytes.CutPrefix(data, []byte("---\n"))
	if !ok {
		return nil, errNoFrontmatter
	}
	end := bytes.Index(rest, []byte("\n---"))
	if end < 0 {
		return nil, errNoFrontmatter
	}
	fm := map[string]any{}
	if err := yaml.Unmarshal(rest[:end], &fm); err != nil {
		return nil, err
	}
	return fm, nil
}

var errNoFrontmatter = errors.New("SKILL.md has no frontmatter")

// listResourcesModern lists the server's resources with the skills under
// skill:// (the extension's scheme) instead of cpictl://skills/.
func (s *Server) listResourcesModern(ctx context.Context) []Resource {
	res := []Resource{}
	for _, r := range s.listResources(ctx) {
		if !strings.HasPrefix(r.URI, skillsResource) {
			res = append(res, r)
		}
	}
	for _, sk := range s.Skills.List(ctx) {
		for _, f := range sk.Files {
			r := Resource{URI: skillURI(sk, f), Name: sk.Name + "/" + f, MIMEType: mimeType(f)}
			if f == "SKILL.md" {
				r.Name, r.Title, r.Description = sk.Name, "Skill "+sk.Name, sk.Description
			}
			res = append(res, r)
		}
	}
	return res
}
