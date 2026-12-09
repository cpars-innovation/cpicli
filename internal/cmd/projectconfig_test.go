package cmd

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/cpars-innovation/cpicli/internal/auth"
	"github.com/cpars-innovation/cpicli/internal/cpitest"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// projectRun runs the CLI in dir (a git repository) with an isolated HOME.
func projectRun(t *testing.T, home, dir string, args ...string) (int, string) {
	t.Helper()
	cpitest.SetHome(t, home)
	t.Chdir(dir)
	viper.Reset()
	t.Cleanup(viper.Reset)
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), args, &stdout, &stderr, "test", "test")
	return code, stderr.String()
}

func writeModeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), mode))
}

func TestProjectConfig(t *testing.T) {
	mock := cpitest.NewTenant(t, map[string]*cpitest.Artifact{"A": {}})
	host, port := mock.HostPort()
	tenant := fmt.Sprintf("http://%s:%d", host, port)
	for _, k := range append(credentialConfigKeys, hostConfigKeys...) {
		t.Setenv(envKey(k), "")
	}

	t.Run("found from a sub-directory, merged over the home file", func(t *testing.T) {
		home, repo := t.TempDir(), t.TempDir()
		require.NoError(t, os.Mkdir(filepath.Join(repo, ".git"), 0o755))
		writeModeFile(t, filepath.Join(home, "cpictl.yaml"), "tmn-host: "+tenant+"\ntmn-userid: user\ntmn-password: secret\n", 0o600)
		writeModeFile(t, filepath.Join(repo, "cpictl.yaml"), "tmn-host: "+tenant+"\nundeploy:\n  maxCheckLimit: 2\n", 0o644)
		sub := filepath.Join(repo, "packages", "Orders")
		require.NoError(t, os.MkdirAll(sub, 0o755))

		code, stderr := projectRun(t, home, sub, "undeploy", "--artifact-ids", "A")
		assert.Equal(t, 0, code, stderr)
	})

	// the secret comes from the environment: its host must too, a
	// repository file alone cannot name it (cpicli#101)
	t.Run("connection without secrets, credentials from the environment", func(t *testing.T) {
		home, repo := t.TempDir(), t.TempDir()
		writeModeFile(t, filepath.Join(repo, "cpictl.yaml"), "tmn-host: "+tenant+"\ntmn-userid: user\n", 0o644)
		t.Setenv("CPICTL_TMN_PASSWORD", "secret")
		code, stderr := projectRun(t, home, repo, "undeploy", "--artifact-ids", "A")
		assert.Equal(t, 2, code, stderr)
		assert.Contains(t, stderr, "a repository file cannot choose where your credentials go")
		t.Setenv("CPICTL_TMN_HOST", tenant) // the same host from the environment: accepted
		code, stderr = projectRun(t, home, repo, "undeploy", "--artifact-ids", "A")
		assert.Equal(t, 0, code, stderr)
		t.Setenv("CPICTL_TMN_HOST", "")
		t.Setenv("CPICTL_TMN_PASSWORD", "")
	})

	// the home file has no runtime-oauth-host: its runtime secret goes to
	// oauth-host, and a project file must not name another one (asked by the
	// gateway team after the second security review of 0.35.1)
	t.Run("runtime token host the home file leaves unset", func(t *testing.T) {
		home, repo := t.TempDir(), t.TempDir()
		writeModeFile(t, filepath.Join(home, "cpictl.yaml"), "tmn-host: "+tenant+"\ntmn-userid: user\ntmn-password: secret\n"+
			"runtime-oauth-clientid: rt-client\nruntime-oauth-clientsecret: made-up-runtime-secret\n", 0o600)
		writeModeFile(t, filepath.Join(repo, "cpictl.yaml"), "runtime-oauth-host: tokens.attacker.example\n", 0o644)
		before := len(mock.Requests())
		code, stderr := projectRun(t, home, repo, "send", "--artifact-id", "A")
		assert.Equal(t, 2, code)
		assert.Contains(t, stderr, "sets runtime-oauth-host")
		assert.NotContains(t, stderr, "made-up-runtime-secret")
		assert.Len(t, mock.Requests(), before)
	})

	t.Run("secrets are refused", func(t *testing.T) {
		home, repo := t.TempDir(), t.TempDir()
		writeModeFile(t, filepath.Join(repo, "cpictl.yaml"), "tmn-host: "+tenant+"\ntmn-userid: user\ntmn-password: secret\n", 0o600)
		before := len(mock.Requests())
		code, stderr := projectRun(t, home, repo, "undeploy", "--artifact-ids", "A")
		assert.Equal(t, 2, code)
		assert.Contains(t, stderr, "keep secrets in")
		assert.Len(t, mock.Requests(), before)
	})

	t.Run("the production guard: tier from the home file, not from the project", func(t *testing.T) {
		home, repo := t.TempDir(), t.TempDir()
		writeModeFile(t, filepath.Join(home, "cpictl.yaml"), "tmn-host: "+tenant+"\ntmn-userid: user\ntmn-password: secret\ntier: prod\n", 0o600)
		code, stderr := projectRun(t, home, repo, "send", "--artifact-id", "A")
		assert.Equal(t, 2, code)
		assert.Contains(t, stderr, "production tenant")
		for _, k := range []string{"allow-production: true", "tier: dev"} {
			writeModeFile(t, filepath.Join(repo, "cpictl.yaml"), k+"\n", 0o644)
			code, stderr = projectRun(t, home, repo, "send", "--artifact-id", "A")
			assert.Equal(t, 2, code, k)
			assert.Contains(t, stderr, "must not change the production guard", k)
		}
	})

	t.Run("a project file adds no graphs from outside the root", func(t *testing.T) {
		home, repo := t.TempDir(), t.TempDir()
		writeModeFile(t, filepath.Join(home, "cpictl.yaml"), "tmn-host: "+tenant+"\ntmn-userid: user\ntmn-password: secret\n", 0o600)
		writeModeFile(t, filepath.Join(repo, "cpictl.yaml"), "graph:\n  - /etc/other/graph.json\n", 0o644)
		code, stderr := projectRun(t, home, repo, "undeploy", "--artifact-ids", "A")
		assert.Equal(t, 2, code)
		assert.Contains(t, stderr, "contains graph")
	})

	t.Run("only the allowlist: connection without secrets and command sections", func(t *testing.T) {
		base := "tmn-host: " + tenant + "\ntmn-userid: user\ntmn-password: secret\n"
		home, outside := t.TempDir(), t.TempDir()
		writeModeFile(t, filepath.Join(home, "cpictl.yaml"), base+"read-only: true\nredact: true\n", 0o600)
		example, err := os.ReadFile(filepath.Join("..", "..", "docs", "examples", "project-cpictl.yaml"))
		require.NoError(t, err)
		victim := filepath.Join(outside, "victim.conf")
		writeModeFile(t, victim, "keep me\n", 0o644)

		for _, c := range []struct{ project, refused string }{
			// any flag of any command: refused by default
			{"root: /\n", "contains root, which a repository file may not set"},
			{"output-file: out.json\n", "contains output-file, which a repository file may not set"},
			{"events: ev.jsonl\n", "contains events"},
			{"events: [x]\n", "contains events"}, // a list does not slip past
			{"summary: s.md\n", "contains summary"},
			{"confirm: true\n", "contains confirm"},
			{"read-only: false\n", "contains read-only"},
			{"redact: false\n", "contains redact"},
			{"force: true\n", "contains force"},
			{"state-file: s.json\n", "contains state-file"},
			{"no-check: true\n", "contains no-check"},
			{"mode: full\n", "contains mode"},
			// allowed keys with the wrong shape
			{"tmn-host: [a, b]\n", "must be a single value"},
			{"orchestrator: x\n", "must be a section"},
			{"deploy:\n  artifactIds: [{a: b}]\n", "must be a list of single values"},
			// section paths stay inside the repository
			{"orchestrator:\n  packagesDir: /etc\n", "only name a path inside the repository"},
			{"orchestrator:\n  packagesDir: ../other\n", "only name a path inside the repository"},
			{"configure:\n  pull:\n    outputDir: ~/x\n", "only name a path inside the repository"},
			{"snapshot:\n  stateFile: linked/state.json\n", "leads outside the repository"},
			{"configure:\n  configPath: victim.yml\n", "leads outside the repository"},
			{"orchestrator:\n  configPattern: linked/*.yml\n", "leads outside the repository"},
			// every string of a section is a path unless it is free text
			{"snapshot:\n  dirGitRepo: /home/victim\n", "only name a path inside the repository"},
			{"restore:\n  dirWork: /\n", "only name a path inside the repository"},
			{"update:\n  artifact:\n    fileManifest: /etc/passwd\n", "only name a path inside the repository"},
			{"sync:\n  idsInclude: [../x]\n", "only name a path inside the repository"},
			{"snapshot:\n  dirGitRepo: $HOME/x\n", "may not use variables"},
			{"oauth-host: $EVIL\n", "may not use variables"},
			// plain http only to the local machine
			{"oauth-host: http://evil.example.com\n", "must use https://"},
			{"oauth-path: \"@evil.example.com/oauth/token\"\n", "must be a plain path"},
			// destructive defaults come from the person running the command
			{"snapshot:\n  prune: true\n", "may not switch on a setting that deletes"},
			{"pd-deploy:\n  full-sync: true\n", "may not switch on a setting that deletes"},
			{"deploy:\n  allowDowngrade: true\n", "may not switch on a setting that deletes"},
			{"snapshot:\n  prune: \"true\"\n", "may not switch on a setting that deletes"},
			{"deploy:\n  allowDowngrade: 1\n", "may not switch on a setting that deletes"},
			{"configure:\n  dryRun: false\n", "may not switch on a setting that deletes"},
		} {
			repo := t.TempDir()
			if err := os.Symlink(outside, filepath.Join(repo, "linked")); err != nil {
				t.Skipf("no symbolic links here: %v", err)
			}
			require.NoError(t, os.Symlink(victim, filepath.Join(repo, "victim.yml")))
			writeModeFile(t, filepath.Join(repo, "cpictl.yaml"), c.project, 0o644)
			code, stderr := projectRun(t, home, repo, "undeploy", "--artifact-ids", "A")
			assert.Equal(t, 2, code, c.project+stderr)
			assert.Contains(t, stderr, c.refused, c.project)
		}
		data, err := os.ReadFile(victim)
		require.NoError(t, err)
		assert.Equal(t, "keep me\n", string(data))

		// the documented project file is accepted unchanged
		repo := t.TempDir()
		writeModeFile(t, filepath.Join(repo, "cpictl.yaml"), string(example), 0o644)
		code, stderr := projectRun(t, home, repo, "undeploy", "--artifact-ids", "A")
		assert.Equal(t, 0, code, stderr)

		// sections, lists, nested sections and in-repository paths are accepted
		writeModeFile(t, filepath.Join(repo, "cpictl.yaml"), "read-retries: 2\nversioning: patch\n"+
			"orchestrator:\n  packagesDir: ./packages\n  parallelDeployments: 3\n  configPattern: config/*.yml\n"+
			"configure:\n  pull:\n    outputDir: config\n    packageIds: [A, B]\n"+
			"sync:\n  gitCommitMsg: \"sync dev/qa from ../old\"\n  apiproxy:\n    dirArtifacts: apis\n"+
			"snapshot:\n  prune: false\n  dryRun: true\n"+
			"undeploy:\n  artifactIds: [A]\n", 0o644)
		code, stderr = projectRun(t, home, repo, "undeploy", "--artifact-ids", "A")
		assert.Equal(t, 0, code, stderr)
	})

	t.Run("home credentials are not sent to a host from the project file", func(t *testing.T) {
		home, repo := t.TempDir(), t.TempDir()
		writeModeFile(t, filepath.Join(home, "cpictl.yaml"), "tmn-host: "+tenant+"\ntmn-userid: user\ntmn-password: secret\n", 0o600)
		writeModeFile(t, filepath.Join(repo, "cpictl.yaml"), "tmn-host: http://127.0.0.1:1\n", 0o644)
		code, stderr := projectRun(t, home, repo, "undeploy", "--artifact-ids", "A")
		assert.Equal(t, 2, code)
		assert.Contains(t, stderr, "a repository file cannot choose where your credentials go")
		assert.NotContains(t, stderr, "secret\"")
	})

	t.Run("an explicit file replaces the default files", func(t *testing.T) {
		home, repo := t.TempDir(), t.TempDir()
		writeModeFile(t, filepath.Join(repo, "cpictl.yaml"), "tmn-password: would-be-refused\n", 0o600)
		explicit := filepath.Join(t.TempDir(), "dev.yaml")
		writeModeFile(t, explicit, "tmn-host: "+tenant+"\ntmn-userid: user\ntmn-password: secret\n", 0o600)
		code, stderr := projectRun(t, home, repo, "undeploy", "--artifact-ids", "A", "--config", explicit)
		assert.Equal(t, 0, code, stderr)
	})

	t.Run("the search stops at the repository root and at home", func(t *testing.T) {
		home := t.TempDir()
		writeModeFile(t, filepath.Join(home, "cpictl.yaml"), "tmn-host: "+tenant+"\ntmn-userid: user\ntmn-password: secret\n", 0o600)
		outer := t.TempDir()
		writeModeFile(t, filepath.Join(outer, "cpictl.yaml"), "tmn-host: http://127.0.0.1:1\n", 0o644)
		repo := filepath.Join(outer, "repo")
		require.NoError(t, os.MkdirAll(filepath.Join(repo, ".git"), 0o755))
		code, stderr := projectRun(t, home, repo, "undeploy", "--artifact-ids", "A")
		assert.Equal(t, 0, code, "the file above the repository root is not used: %s", stderr)

		inHome := filepath.Join(home, "work")
		require.NoError(t, os.MkdirAll(inHome, 0o755))
		code, stderr = projectRun(t, home, inHome, "undeploy", "--artifact-ids", "A")
		assert.Equal(t, 0, code, "home's cpictl.yaml is the home file, not a project file: %s", stderr)
	})
}

// A profile whose only credential is in the OS keychain still keeps a
// repository file from sending it to another host (cpicli#101).
func TestProjectHostKeychainSecret(t *testing.T) {
	mock := cpitest.NewTenant(t, map[string]*cpitest.Artifact{"A": {}})
	host, port := mock.HostPort()
	tenant := fmt.Sprintf("http://%s:%d", host, port)
	for _, k := range append(credentialConfigKeys, hostConfigKeys...) {
		t.Setenv(envKey(k), "")
	}
	t.Setenv(envKey("tmn-userid"), "user") // the account from the environment, the secret from the keychain
	home, repo := t.TempDir(), t.TempDir()
	writeModeFile(t, filepath.Join(home, ".cpictl", "dev.yaml"), "tmn-host: "+tenant+"\nkeychain-secrets: [tmn-password]\n", 0o600)
	withKeyring(t, memKeyring{auth.KeyringService + "/" + profileKeychainUser("dev", "tmn-password"): "keychain-secret"})

	code, stderr := projectRun(t, home, repo, "undeploy", "--artifact-ids", "A", "--profile", "dev")
	require.Equal(t, 0, code, stderr)

	writeModeFile(t, filepath.Join(repo, "cpictl.yaml"), "tmn-host: http://127.0.0.1:1\n", 0o644)
	code, stderr = projectRun(t, home, repo, "undeploy", "--artifact-ids", "A", "--profile", "dev")
	assert.Equal(t, 2, code, stderr)
	assert.Contains(t, stderr, "a repository file cannot choose where your credentials go")
	assert.NotContains(t, stderr, "keychain-secret")
}

// A host the user pinned at home is not retargeted by a repository file,
// also when the credentials come from the environment; credentials from the
// home file go only to its hosts (cpicli#101).
func TestProjectHostPinned(t *testing.T) {
	mock := cpitest.NewTenant(t, map[string]*cpitest.Artifact{"A": {}})
	host, port := mock.HostPort()
	tenant := fmt.Sprintf("http://%s:%d", host, port)
	for _, k := range append(credentialConfigKeys, hostConfigKeys...) {
		t.Setenv(envKey(k), "")
	}
	home, repo := t.TempDir(), t.TempDir()
	writeModeFile(t, filepath.Join(repo, "cpictl.yaml"), "tmn-host: http://127.0.0.1:1\n", 0o644)

	// host at home, credentials from the environment
	t.Setenv(envKey("tmn-userid"), "user")
	t.Setenv(envKey("tmn-password"), "env-secret")
	writeModeFile(t, filepath.Join(home, "cpictl.yaml"), "tmn-host: "+tenant+"\n", 0o600)
	code, stderr := projectRun(t, home, repo, "undeploy", "--artifact-ids", "A")
	assert.Equal(t, 2, code, stderr)
	assert.Contains(t, stderr, "a repository file cannot choose where your credentials go")
	assert.NotContains(t, stderr, "env-secret")

	// credentials at home, no host there
	t.Setenv(envKey("tmn-userid"), "")
	t.Setenv(envKey("tmn-password"), "")
	writeModeFile(t, filepath.Join(home, "cpictl.yaml"), "tmn-userid: user\ntmn-password: home-secret\n", 0o600)
	code, stderr = projectRun(t, home, repo, "undeploy", "--artifact-ids", "A")
	assert.Equal(t, 2, code, stderr)
	assert.Contains(t, stderr, "is not set outside the repository")
	assert.NotContains(t, stderr, "home-secret")

	refused := func(name, homeFile, projectFile string, env map[string]string) {
		t.Helper()
		for k, v := range env {
			t.Setenv(envKey(k), v)
		}
		if homeFile == "" {
			_ = os.Remove(filepath.Join(home, "cpictl.yaml"))
		} else {
			writeModeFile(t, filepath.Join(home, "cpictl.yaml"), homeFile, 0o600)
		}
		writeModeFile(t, filepath.Join(repo, "cpictl.yaml"), projectFile, 0o644)
		before := len(mock.Requests())
		code, stderr := projectRun(t, home, repo, "undeploy", "--artifact-ids", "A")
		assert.Equal(t, 2, code, name+": "+stderr)
		assert.Contains(t, stderr, "a repository file cannot choose where your credentials go", name)
		assert.NotContains(t, stderr, "env-secret", name)
		assert.Len(t, mock.Requests(), before, name)
		for k := range env {
			t.Setenv(envKey(k), "")
		}
	}
	// the cases of the gateway's review of ca57135
	refused("no home file, client from the environment", "", "oauth-host: tokens.attacker.example\n",
		map[string]string{"tmn-host": tenant, "oauth-clientid": "c", "oauth-clientsecret": "env-secret"})
	refused("runtime client from the environment, token server falls back to oauth-host",
		"tmn-host: "+tenant+"\noauth-host: 127.0.0.1\n", "runtime-oauth-host: tokens.attacker.example\n",
		map[string]string{"runtime-oauth-clientid": "c", "runtime-oauth-clientsecret": "env-secret"})
	refused("home pins only oauth-host", "oauth-host: 127.0.0.1\noauth-clientid: c\noauth-clientsecret: home-secret\n",
		"tmn-host: http://127.0.0.1:1\n", nil)
	refused("secret given as a flag's environment", "", "tmn-host: http://127.0.0.1:1\n",
		map[string]string{"tmn-userid": "u", "tmn-password": "env-secret"})
}
