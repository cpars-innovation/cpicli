package cmd

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// mcpModeRank orders the MCP modes from narrow to wide; no mode is the
// widest (all tools).
var mcpModeRank = map[string]int{"discover": 0, "operate": 1, "develop": 2, "full": 3, "": 3}

// checkProjectBoundaries keeps a repository cpictl.yaml from widening what
// the MCP server may reach or do, and from writing files outside the
// repository (cpicli#101). A project file is merged over the home file, so
// a key the user set at home is only accepted when the project value is at
// least as narrow; keys that can only widen are refused.
func checkProjectBoundaries(project, home *configFile) error {
	in := func(f *configFile, k string) bool { return f != nil && f.v.InConfig(k) }
	refuse := func(k, why string) error {
		return fmt.Errorf("%s contains %s: set it in the profile, $HOME/cpictl.yaml or with --%s (a repository file must not %s)", project.path, k, k, why)
	}
	p := project.v
	// root confines every path of the MCP tools; opt-in only adds tools
	if in(project, "root") {
		return refuse("root", "move the directory the MCP server is confined to")
	}
	if in(project, "opt-in") {
		return refuse("opt-in", "offer more MCP tools")
	}
	if in(project, "mode") {
		if r, ok := mcpModeRank[p.GetString("mode")]; ok && in(home, "mode") && r > mcpModeRank[home.v.GetString("mode")] {
			return refuse("mode", "widen the MCP mode set at home")
		}
	}
	// lists replace the home list when merged: allowed only where the home
	// file sets none
	for _, group := range [][]string{{"tools", "toolset"}, {"disable-tools"}, {"mask-pattern"}, {"branch-policy"}} {
		for _, k := range group {
			if !in(project, k) {
				continue
			}
			for _, hk := range group {
				if in(home, hk) && !slices.Equal(home.v.GetStringSlice(hk), p.GetStringSlice(hk)) {
					return refuse(k, "replace the "+hk+" set at home")
				}
			}
		}
	}
	if in(project, "loop-required") && in(home, "loop-required") && home.v.GetBool("loop-required") && !p.GetBool("loop-required") {
		return refuse("loop-required", "lift the loop requirement set at home")
	}
	for _, k := range []string{"loop-max-iterations", "loop-max-deploys", "loop-max-same-errors", "loop-max-minutes"} {
		if in(project, k) && in(home, k) {
			if h, v := home.v.GetInt(k), p.GetInt(k); h > 0 && (v <= 0 || v > h) {
				return refuse(k, "raise the cap set at home")
			}
		}
	}
	// files cpictl appends to stay inside the repository
	for _, k := range []string{"events", "summary"} {
		if !in(project, k) {
			continue
		}
		v := p.GetString(k)
		if v == "-" || v == "off" || v == "" {
			continue
		}
		if filepath.IsAbs(v) || filepath.VolumeName(v) != "" || strings.HasPrefix(v, `\`) || slices.Contains(strings.FieldsFunc(v, func(r rune) bool { return r == '/' || r == '\\' }), "..") {
			return fmt.Errorf("%s sets %s to %q: a repository file may only name a file inside the repository (a relative path without ..); set other paths in the profile, $HOME/cpictl.yaml or with --%s", project.path, k, v, k)
		}
	}
	return nil
}
