package ops

import (
	"cmp"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cpars-innovation/cpicli/internal/output"
	"github.com/cpars-innovation/cpicli/pkg/iflow"
)

// CopyIFlowFiles is CopyIFlow for a flow in memory, path -> content; the
// source stays as it is. FromID, FromDir and TargetDir are not used.
func CopyIFlowFiles(files map[string][]byte, o IFlowCopyOptions) (map[string][]byte, *IFlowCopyResult, error) {
	dir, err := os.MkdirTemp("", "iflow-copy-")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(dir)
	from, to := filepath.Join(dir, "from"), filepath.Join(dir, "to")
	for p, data := range files {
		if !filepath.IsLocal(filepath.FromSlash(p)) {
			return nil, nil, output.Usagef("unusable file name %q", p)
		}
		name := filepath.Join(from, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			return nil, nil, err
		}
		if err := os.WriteFile(name, data, 0o600); err != nil {
			return nil, nil, err
		}
	}
	o.FromID, o.FromDir, o.TargetDir = "", from, to
	res, err := CopyIFlow(nil, o)
	if err != nil {
		return nil, nil, err
	}
	res.From, res.Dir = res.SourceID, ""
	out := map[string][]byte{}
	err = filepath.WalkDir(to, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(to, p)
		if err == nil {
			out[filepath.ToSlash(rel)], err = os.ReadFile(p)
		}
		return err
	})
	return out, res, err
}

// IFlowChanges are changes in the files of a flow that is not on a tenant yet.
type IFlowChanges struct {
	// Parameters are new values of parameters the flow has.
	Parameters map[string]string `json:"parameters,omitempty"`
	Settings   []SettingChange   `json:"settings,omitempty"`
	// Files are new contents of scripts and stylesheets the flow has, by name.
	Files []NewFile `json:"files,omitempty"`
}

// SettingChange is a new value of a setting a step or adapter has.
type SettingChange struct {
	// Step is the ID of the step or adapter, or its name when only one has it.
	Step  string `json:"step"`
	Key   string `json:"key"`
	Value string `json:"value"`
}

// AdaptIFlow changes files, path -> content, in place. What is not there is an
// error, as is a setting that says what a step is, such as its version.
func AdaptIFlow(files map[string][]byte, c IFlowChanges) error {
	if len(c.Parameters) > 0 {
		p := ResourcesDir + "/parameters.prop"
		now := PropertyValues(files[p])
		for _, k := range slices.Sorted(maps.Keys(c.Parameters)) {
			if _, ok := now[k]; !ok {
				return output.Usagef("the flow has no parameter %q (it has: %s)", k, strings.Join(slices.Sorted(maps.Keys(now)), ", "))
			}
		}
		files[p] = setProperties(files[p], c.Parameters, true)
	}
	for _, f := range c.Files {
		found := ""
		for p := range files {
			if path.Base(p) == f.Name && (path.Dir(p) == ResourcesDir+"/script" || path.Dir(p) == ResourcesDir+"/mapping") && !strings.HasSuffix(p, ".mmap") {
				found = p
			}
		}
		if found == "" {
			return output.Usagef("the flow has no script or stylesheet %q", f.Name)
		}
		files[found] = []byte(f.Text)
	}
	if len(c.Settings) == 0 {
		return nil
	}
	for p, data := range files {
		if !strings.HasSuffix(p, ".iflw") {
			continue
		}
		changes := make([]iflow.Setting, len(c.Settings))
		for i, s := range c.Settings {
			changes[i] = iflow.Setting(s)
		}
		text, err := iflow.SetSettings(data, changes)
		if err != nil {
			return output.Usage(err)
		}
		files[p] = text
		return nil
	}
	return output.Usagef("the flow has no model")
}

// FlowParameter is an externalised parameter of a flow: its value and the
// settings that use it. The value is as stored: it can be a secret.
type FlowParameter struct {
	Name  string         `json:"name"`
	Value string         `json:"value"`
	Uses  []ParameterUse `json:"uses,omitempty"`
}

// ParameterUse is a setting of a step or adapter.
type ParameterUse struct {
	Step string `json:"step"`
	Key  string `json:"key"`
}

// FlowParameters reads the parameters of a flow from fsys (see AnalyzeIFlow).
func FlowParameters(fsys fs.FS) ([]FlowParameter, error) {
	data, err := fs.ReadFile(fsys, ResourcesDir+"/parameters.prop")
	if err != nil {
		return nil, nil // a flow without parameters has no file
	}
	values := PropertyValues(data)
	uses := map[string][]ParameterUse{}
	models, _ := fs.Glob(fsys, ResourcesDir+"/scenarioflows/integrationflow/*.iflw")
	for _, p := range models {
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil, err
		}
		m, err := iflow.Parse(data)
		if err != nil {
			return nil, err
		}
		for _, e := range append(slices.Clone(m.Adapters), slices.Collect(func(yield func(*iflow.Element) bool) {
			for _, id := range m.Order {
				if m.Elements[id].Tag != "messageFlow" && !yield(m.Elements[id]) {
					return
				}
			}
		})...) {
			for _, k := range slices.Sorted(maps.Keys(e.Props)) {
				for _, r := range reParameterRef.FindAllStringSubmatch(e.Props[k], -1) {
					u := ParameterUse{Step: cmp.Or(e.Props["system"], e.Name, e.ID), Key: k}
					if !slices.Contains(uses[r[1]], u) {
						uses[r[1]] = append(uses[r[1]], u)
					}
				}
			}
		}
	}
	out := []FlowParameter{}
	for _, k := range slices.Sorted(maps.Keys(values)) {
		out = append(out, FlowParameter{Name: k, Value: values[k], Uses: uses[k]})
	}
	return out, nil
}
