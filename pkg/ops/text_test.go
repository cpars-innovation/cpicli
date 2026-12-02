package ops

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cpars-innovation/cpicli/internal/cpitest"
	"github.com/cpars-innovation/cpicli/internal/exitcode"
	"github.com/cpars-innovation/cpicli/internal/output"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// A credential's description: inline, or from the vault like the secret
// (an environment variable or file); left out, an update keeps the
// tenant's description, so a vault sync does not wipe one set in the Web
// UI; "" clears it.
func TestCredentialDescription(t *testing.T) {
	t.Setenv("CPICTL_TEST_SECRET", secret)
	t.Setenv("CPICTL_TEST_DESC", "  ERP technical user (from the vault)\n")
	mock := cpitest.NewTenant(t, nil)
	spec := func(d *Text) UserCredentialSpec {
		return UserCredentialSpec{Name: "ERP", User: "svc", Description: d, Password: SecretSource{Env: "CPICTL_TEST_SECRET"}}
	}
	desc := func() any { return mock.Credentials["UserCredentials"]["ERP"]["Description"] }

	_, err := DeployCredential(mock.Executer(), spec(TextOf("set by hand")), false)
	require.NoError(t, err)
	assert.Equal(t, "set by hand", desc())

	res, err := DeployCredential(mock.Executer(), spec(nil), false)
	require.NoError(t, err)
	assert.Equal(t, "UPDATED", res.Action)
	assert.Equal(t, "set by hand", desc(), "no description given: the tenant's stays")
	assert.Equal(t, secret, mock.Credentials["UserCredentials"]["ERP"]["Password"])

	_, err = DeployCredential(mock.Executer(), spec(&Text{Env: "CPICTL_TEST_DESC"}), false)
	require.NoError(t, err)
	assert.Equal(t, "ERP technical user (from the vault)", desc())

	_, err = DeployCredential(mock.Executer(), spec(TextOf("")), false)
	require.NoError(t, err)
	assert.Equal(t, "", desc(), `"" clears it`)

	// a missing source stops the run before anything is written
	before := len(mock.Requests())
	_, err = DeployCredential(mock.Executer(), spec(&Text{Env: "CPICTL_TEST_UNSET"}), false)
	assert.Equal(t, exitcode.Usage, output.ExitCode(err))
	assert.Equal(t, before, len(mock.Requests()))

	// new credentials without a description, of every kind
	_, err = DeployCredential(mock.Executer(), SecureParameterSpec{Name: "K", Value: SecretSource{Env: "CPICTL_TEST_SECRET"}}, false)
	require.NoError(t, err)
	assert.Equal(t, "", mock.Credentials["SecureParameters"]["K"]["Description"])
	_, err = DeployCredential(mock.Executer(), OAuth2CredentialSpec{Name: "G", TokenServiceURL: "https://idp/token", ClientID: "c",
		ClientSecret: SecretSource{Env: "CPICTL_TEST_SECRET"}, Description: &Text{Env: "CPICTL_TEST_DESC"}}, false)
	require.NoError(t, err)
	assert.Equal(t, "ERP technical user (from the vault)", mock.Credentials["OAuth2ClientCredentials"]["G"]["Description"])
}

func TestCredentialsFileDescription(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "d.txt"), []byte("from a file\n"), 0o600))
	file := filepath.Join(dir, "credentials.yml")
	write := func(s string) { require.NoError(t, os.WriteFile(file, []byte(s), 0o600)) }

	write(`userCredentials:
  - {name: A, user: a, password: {env: X}, description: inline text}
  - {name: B, user: b, password: {env: X}, description: {env: CPI_DESC_B}}
  - {name: C, user: c, password: {env: X}}
oauth2Credentials:
  - {name: G, tokenServiceUrl: "https://idp/t", clientId: c, clientSecret: {env: X}, description: {file: d.txt}}
secureParameters:
  - {name: S, value: {env: X}, description: ""}
`)
	f, err := LoadCredentialsFile(file)
	require.NoError(t, err)
	assert.Equal(t, &Text{Value: "inline text"}, f.UserCredentials[0].Description)
	assert.Equal(t, &Text{Env: "CPI_DESC_B"}, f.UserCredentials[1].Description)
	assert.Nil(t, f.UserCredentials[2].Description)
	got, err := f.OAuth2Credentials[0].Description.Resolve("x")
	require.NoError(t, err)
	assert.Equal(t, "from a file", got, "relative to the credentials file")
	assert.Equal(t, &Text{}, f.SecureParameters[0].Description, `"" is given (clears), not left out`)

	for _, bad := range []string{
		`{env: A, file: b}`, `{vault: a}`, `{}`, `[a]`,
	} {
		write("userCredentials:\n  - {name: A, user: a, password: {env: X}, description: " + bad + "}\n")
		_, err := LoadCredentialsFile(file)
		assert.Error(t, err, bad)
	}

	// written back as it was given (backup create)
	out, err := yaml.Marshal(map[string]*Text{"a": TextOf("x"), "b": {Env: "E"}})
	require.NoError(t, err)
	assert.Equal(t, "a: x\nb:\n    env: E\n", string(out))
}

// An update that leaves the description out writes nothing when the
// tenant's answer has no description to keep (a PUT replaces the entity,
// it would wipe it); with one given it goes ahead.
func TestCredentialDescriptionUnreadable(t *testing.T) {
	t.Setenv("CPICTL_TEST_SECRET", secret)
	mock := cpitest.NewTenant(t, nil)
	mock.Credentials = map[string]map[string]map[string]any{"UserCredentials": {"ERP": {"Name": "ERP", "User": "svc", "Kind": "default"}}}
	spec := UserCredentialSpec{Name: "ERP", User: "svc", Password: SecretSource{Env: "CPICTL_TEST_SECRET"}}
	_, err := DeployCredential(mock.Executer(), spec, false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no description to keep")
	assert.Zero(t, mock.Count("PUT /api/v1/UserCredentials('ERP')"))
	assert.NotContains(t, err.Error(), secret)

	spec.Description = TextOf("given")
	_, err = DeployCredential(mock.Executer(), spec, false)
	require.NoError(t, err)
	assert.Equal(t, "given", mock.Credentials["UserCredentials"]["ERP"]["Description"])

	// null is an empty description: kept as empty
	mock.Credentials["UserCredentials"]["ERP"]["Description"] = nil
	spec.Description = nil
	_, err = DeployCredential(mock.Executer(), spec, false)
	require.NoError(t, err)
	assert.Equal(t, "", mock.Credentials["UserCredentials"]["ERP"]["Description"])
}

// A Description that is not text in the tenant's answer counts as unread:
// the update stops, the credential still exists (delete works).
func TestCredentialDescriptionNotText(t *testing.T) {
	t.Setenv("CPICTL_TEST_SECRET", secret)
	mock := cpitest.NewTenant(t, nil)
	mock.Credentials = map[string]map[string]map[string]any{"UserCredentials": {"ERP": {"Name": "ERP", "User": "svc", "Description": 42}}}
	_, err := DeployCredential(mock.Executer(), UserCredentialSpec{Name: "ERP", User: "svc", Password: SecretSource{Env: "CPICTL_TEST_SECRET"}}, false)
	assert.ErrorContains(t, err, "no description to keep")
	res, err := DeleteCredential(mock.Executer(), "user", "ERP")
	require.NoError(t, err)
	assert.Equal(t, "DELETED", res.Action)
}
