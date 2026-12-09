package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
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
	projectOutputs, projectOutputRoot = map[string]string{}, ""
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
	// confirm answers the question of a destructive command (delete,
	// unlock, restore): only the person running it may
	if in(project, "confirm") {
		return refuse("confirm", "confirm a destructive command")
	}
	// guards the user switched on stay on
	for _, k := range []string{"read-only", "loop-required", "redact"} {
		if in(project, k) && in(home, k) && home.v.GetBool(k) && !p.GetBool(k) {
			return refuse(k, "switch off "+k+" set at home")
		}
	}
	for _, k := range []string{"loop-max-iterations", "loop-max-deploys", "loop-max-same-errors", "loop-max-minutes"} {
		if in(project, k) && in(home, k) {
			if h, v := home.v.GetInt(k), p.GetInt(k); h > 0 && (v <= 0 || v > h) {
				return refuse(k, "raise the cap set at home")
			}
		}
	}
	// files cpictl writes or reads at start stay inside the repository
	for _, k := range []string{"events", "summary", "branch-policy"} {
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
		if k == "branch-policy" {
			// read once at start: resolve links now
			if err := withinRepository(filepath.Dir(project.path), v); err != nil {
				return fmt.Errorf("%s sets %s to %q: %v", project.path, k, v, err)
			}
			continue
		}
		projectOutputs[k] = v
	}
	if len(projectOutputs) > 0 {
		projectOutputRoot = filepath.Dir(project.path)
	}
	return nil
}

// withinRepository refuses a relative path (from the working directory)
// whose resolved target leaves the repository dir.
func withinRepository(dir, p string) error {
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return nil // a missing file fails where it is read
	}
	if real, err = filepath.Abs(real); err != nil {
		return err
	}
	if r, err := filepath.Rel(realDir, real); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return fmt.Errorf("it leads outside the repository %s", dir)
	}
	return nil
}

// projectOutputs are the events and summary files named by the project
// file, projectOutputRoot the repository they must stay in.
var (
	projectOutputs    = map[string]string{}
	projectOutputRoot string
)

// openOutput opens the file of --events or --summary for writing (flag:
// os.O_TRUNC or os.O_APPEND). A file named by the project file is opened
// through os.Root of the repository and only appended to, so a committed
// symbolic link cannot lead the write outside and nothing is truncated
// (cpicli#101).
func openOutput(cmd *cobra.Command, key, name string, flag int) (*os.File, error) {
	if v, ok := projectOutputs[key]; !ok || v != name || os.Getenv(envKey(key)) != "" {
		return os.OpenFile(name, os.O_CREATE|os.O_WRONLY|flag, 0o644)
	}
	const mode = os.O_APPEND | os.O_CREATE | os.O_WRONLY
	abs, err := filepath.Abs(name)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(projectOutputRoot, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("%s is outside the repository %s", name, projectOutputRoot)
	}
	root, err := os.OpenRoot(projectOutputRoot)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.OpenFile(rel, mode, 0o644)
}
