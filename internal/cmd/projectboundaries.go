package cmd

import (
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// A repository cpictl.yaml comes with the repository: anyone who can commit
// to it (a colleague, a pull request, an agent editing files) writes it. It
// is therefore limited to an allowlist (cpicli#101): the tenant connection
// without secrets and the command sections with the team's defaults.
// Everything else (any flag of any command) belongs in the profile,
// $HOME/cpictl.yaml or on the command line.

// projectScalarKeys are the top-level keys a project file may set, each a
// single string, number or bool.
var projectScalarKeys = []string{
	"tmn-host", "oauth-host", "oauth-path", "oauth-clientid", "tmn-userid",
	"runtime-oauth-host", "runtime-oauth-clientid", "runtime-userid", "runtime-location-id",
	"read-retries", "versioning",
}

// projectSections are the command sections a project file may set (read by
// the commands as defaults: orchestrator.packagesDir, configure.configPath,
// ...). Their values are strings, numbers, bools or lists of them; nested
// sections (configure.pull, sync.apiproxy, update.artifact) are allowed.
var projectSections = []string{
	"compare", "components", "configure", "deploy", "drift", "lint", "orchestrator",
	"pd-deploy", "pd-snapshot", "restore", "snapshot", "sync", "undeploy", "update",
}

// projectTextKey matches the section keys that hold free text (commit
// message and author): every other string in a section is checked as a
// path, whatever its name (viper keys are lower case).
var projectTextKey = regexp.MustCompile(`\.gitcommit(msg|user|email)$`)

// projectVariable is what os.ExpandEnv would replace ($NAME, ${NAME}, $1,
// $$, ...): values are expanded later, so $HOME would lead anywhere. A $
// at the end or before ) or | (a regex anchor) stays.
var projectVariable = regexp.MustCompile(`\$[A-Za-z0-9_{*#$@!?-]`)

// projectOAuthPath is the token path a repository file may set: nothing
// that moves the token request to another host ("@evil.example.com/x").
var projectOAuthPath = regexp.MustCompile(`^/[A-Za-z0-9/._~-]*$`)

// projectDestructive are section settings a repository file may not switch
// on: they delete, downgrade or overwrite on the tenant, so they are given on
// the command line (or in the profile) by the person running the command.
var projectDestructive = map[string]bool{
	"fullsync": true, "full-sync": true, "allowdowngrade": true, "prune": true, "overwritelocal": true, "overwrite-local": true, "dryrun": false, "dry-run": false,
}

// checkProjectAllowlist refuses every key of the project file outside the
// allowlist, values of the wrong shape, and paths leading out of the
// repository (also through symbolic links).
func checkProjectAllowlist(project *configFile) error {
	repo := filepath.Dir(project.path)
	settings := project.v.AllSettings()
	keys := make([]string, 0, len(settings))
	for k := range settings {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := settings[k]
		switch {
		case slices.Contains(projectScalarKeys, k):
			if !isScalar(v) {
				return fmt.Errorf("%s: %s must be a single value", project.path, k)
			}
			if s, ok := v.(string); ok {
				if projectVariable.MatchString(s) {
					return fmt.Errorf("%s sets %s to %q: a repository file may not use variables ($NAME)", project.path, k, s)
				}
				if k == "oauth-path" && (!projectOAuthPath.MatchString(s) || strings.Contains(s, "//")) {
					return fmt.Errorf("%s sets oauth-path to %q: it must be a plain path such as /oauth/token (/ followed by letters, digits and / . _ ~ -)", project.path, s)
				}
				if slices.Contains(hostConfigKeys, k) && plainHTTP(s) {
					return fmt.Errorf("%s sets %s to %q: a host from a repository file must use https:// (plain http only for localhost)", project.path, k, s)
				}
			}
		case slices.Contains(projectSections, k):
			if _, ok := v.(map[string]any); !ok {
				return fmt.Errorf("%s: %s must be a section (%s:\n  <key>: <value>)", project.path, k, k)
			}
			if err := checkProjectSection(project.path, repo, k, v); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%s contains %s, which a repository file may not set: put it in your profile, $HOME/cpictl.yaml or on the command line (--%s). "+
				"A repository file may set only %s and the command sections (%s); see docs/configuration.md#project-file and the 0.44.0 release notes",
				project.path, k, k, strings.Join(projectScalarKeys, ", "), strings.Join(projectSections, ", "))
		}
	}
	return nil
}

func checkProjectSection(file, repo, key string, v any) error {
	switch t := v.(type) {
	case map[string]any:
		for sub, sv := range t {
			if err := checkProjectSection(file, repo, key+"."+sub, sv); err != nil {
				return err
			}
		}
		return nil
	case []any:
		for _, e := range t {
			if !isScalar(e) {
				return fmt.Errorf("%s: %s must be a list of single values", file, key)
			}
			if err := checkProjectValue(file, repo, key, e); err != nil {
				return err
			}
		}
		return nil
	}
	if !isScalar(v) {
		return fmt.Errorf("%s: %s must be a single value or a list", file, key)
	}
	if want, ok := projectDestructive[key[strings.LastIndex(key, ".")+1:]]; ok && destructive(v, want) {
		return fmt.Errorf("%s sets %s to %v: a repository file may not switch on a setting that deletes, downgrades or overwrites on the tenant. "+
			"Give it on the command line (or in your profile) when you mean it", file, key, v)
	}
	return checkProjectValue(file, repo, key, v)
}

// checkProjectValue checks a string of a section: no variables (they would
// be expanded later, e.g. $HOME), and a path inside the repository unless
// the key holds free text.
func checkProjectValue(file, repo, key string, v any) error {
	s, ok := v.(string)
	if !ok || s == "" {
		return nil
	}
	if projectVariable.MatchString(s) {
		return fmt.Errorf("%s sets %s to %q: a repository file may not use variables ($NAME)", file, key, s)
	}
	if projectTextKey.MatchString(key) {
		// the commit author goes into a git header: one line
		if !strings.HasSuffix(key, "msg") && strings.ContainsAny(s, "\r\n\x00") {
			return fmt.Errorf("%s sets %s to %q: it must be a single line", file, key, s)
		}
		return nil
	}
	if err := withinRepository(repo, s); err != nil {
		return fmt.Errorf("%s sets %s to %q: %v", file, key, s, err)
	}
	return nil
}

// destructive reports whether v, read as the flag would read it ("true",
// 1 and true alike), is the value want.
func destructive(v any, want bool) bool {
	b, err := strconv.ParseBool(strings.TrimSpace(fmt.Sprint(v)))
	return err == nil && b == want
}

// plainHTTP is an http:// URL to anything but the local machine.
func plainHTTP(s string) bool {
	rest, ok := strings.CutPrefix(strings.ToLower(strings.TrimSpace(s)), "http://")
	if !ok {
		return false
	}
	host, _, _ := strings.Cut(rest, "/")
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	return host != "localhost" && host != "127.0.0.1" && host != "::1"
}

func isScalar(v any) bool {
	switch v.(type) {
	case string, bool, int, int64, float64, uint64, nil:
		return true
	}
	return false
}

// withinRepository accepts a path from the project file only when it is
// relative, has no "..", and its nearest existing part resolves (symbolic
// links followed) inside the repository. Relative paths are read from the
// working directory, which is inside the repository (the project file is
// found from there).
func withinRepository(repo, p string) error {
	if filepath.IsAbs(p) || filepath.VolumeName(p) != "" || strings.HasPrefix(p, `\`) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") ||
		slices.Contains(strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }), "..") {
		return fmt.Errorf("a repository file may only name a path inside the repository (relative, without ..)")
	}
	if i := strings.IndexAny(p, "*?["); i >= 0 { // a pattern: check the folder before it
		p = filepath.Dir(p[:i] + "x")
	}
	realRepo, err := filepath.EvalSymlinks(repo)
	if err == nil {
		realRepo, err = filepath.Abs(realRepo)
	}
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return err
	}
	// the nearest existing part: links in it are resolved
	existing := abs
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}
		existing = parent
	}
	real, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return fmt.Errorf("it cannot be resolved: %v", err)
	}
	if real, err = filepath.Abs(real); err != nil {
		return err
	}
	if !isWithin(realRepo, real) {
		return fmt.Errorf("it leads outside the repository %s (through a symbolic link)", repo)
	}
	return nil
}

func isWithin(dir, p string) bool {
	r, err := filepath.Rel(dir, p)
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) && !filepath.IsAbs(r)
}

// checkStateDir refuses a state folder (.cpi, where discover, graph, deploy
// and snapshot write their files) that is, or holds, a symbolic link
// leading out of the working directory: a repository could otherwise commit
// .cpi -> $HOME and have cpictl overwrite files there (cpicli#101).
func checkStateDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return nil // none yet
	}
	rawCwd, err := os.Getwd()
	if err != nil {
		return nil
	}
	cwd, err := filepath.EvalSymlinks(rawCwd)
	if err != nil {
		return nil
	}
	outside := func(p string) bool {
		// absolute first: a relative link (.cpi -> st) resolves to a
		// relative path, and Abs would join it to the raw working folder,
		// which on Windows may be spelled with short names (RUNNER~1)
		// while cwd is resolved to the long ones
		abs, err := filepath.Abs(p)
		if err != nil {
			return false
		}
		real, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return false // a broken link: writing through it fails or creates the target, checked below
		}
		return !isWithin(cwd, real)
	}
	refuse := func(p string) error {
		return fmt.Errorf("%s is a symbolic link that leads outside the working directory: cpictl writes its state there. Replace it with a folder or file of its own", p)
	}
	var check fs.WalkDirFunc
	if info.Mode()&os.ModeSymlink != 0 && outside(dir) {
		return refuse(dir)
	}
	if !info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
		return nil
	}
	// every level (.cpi/secrets, .cpi/loops, ...). WalkDir does not follow
	// links: a link to a folder inside is walked on its own (resolved), so
	// .cpi -> st with st/discovery.json -> /outside is found too
	seen := map[string]bool{}
	var walk func(root string) error
	walk = func(root string) error {
		real, err := filepath.EvalSymlinks(root)
		if err != nil || seen[real] {
			return nil
		}
		seen[real] = true
		return filepath.WalkDir(real, check)
	}
	check = func(p string, e os.DirEntry, err error) error {
		if err != nil || e.Type()&os.ModeSymlink == 0 {
			return nil
		}
		if outside(p) {
			return refuse(p)
		}
		// a dangling link: the first write creates its target, which only the
		// kernel resolves (s/../../x after s -> .): refuse every one
		fi, err := os.Stat(p)
		if err != nil {
			return fmt.Errorf("%s is a symbolic link to nothing: cpictl writes its state in .cpi. Remove it", p)
		}
		if fi.IsDir() {
			return walk(p)
		}
		return nil
	}
	return walk(dir)
}
