package ops

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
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
	t.Setenv("CPI_DESC_TEST", "  ERP technical user (from the vault)\n")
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

	_, err = DeployCredential(mock.Executer(), spec(&Text{Env: "CPI_DESC_TEST"}), false)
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
		ClientSecret: SecretSource{Env: "CPICTL_TEST_SECRET"}, Description: &Text{Env: "CPI_DESC_TEST"}}, false)
	require.NoError(t, err)
	assert.Equal(t, "ERP technical user (from the vault)", mock.Credentials["OAuth2ClientCredentials"]["G"]["Description"])
}

func TestCredentialsFileDescription(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "credentials.yml")
	write := func(s string) { require.NoError(t, os.WriteFile(file, []byte(s), 0o600)) }

	write(`userCredentials:
  - {name: A, user: a, password: {env: X}, description: "  inline text  "}
  - {name: B, user: b, password: {env: X}, description: {env: CPI_DESC_B}}
  - {name: C, user: c, password: {env: X}}
secureParameters:
  - {name: S, value: {env: X}, description: ""}
`)
	f, err := LoadCredentialsFile(file)
	require.NoError(t, err)
	got, err := f.UserCredentials[0].Description.Resolve("x")
	require.NoError(t, err)
	assert.Equal(t, "inline text", got, "trimmed like a description from the vault")
	assert.Equal(t, &Text{Env: "CPI_DESC_B"}, f.UserCredentials[1].Description)
	assert.Nil(t, f.UserCredentials[2].Description)
	assert.Equal(t, &Text{}, f.SecureParameters[0].Description, `"" is given (clears), not left out`)

	for _, bad := range []string{
		`{env: CPI_DESC_A, file: b}`, `{vault: a}`, `{}`, `[a]`, `42`, `true`, `1.5`,
		`{file: d.txt}`, // no files: a path can name a secret's file (cpicli#94)
	} {
		write("userCredentials:\n  - {name: A, user: a, password: {env: X}, description: " + bad + "}\n")
		_, err := LoadCredentialsFile(file)
		assert.Error(t, err, bad)
	}
	write("userCredentials:\n  - name: A\n    user: a\n    password: {env: X}\n    description:\n")
	_, err = LoadCredentialsFile(file)
	assert.ErrorContains(t, err, "description has no value", "an empty key is not read as: keep the tenant's")

	// written back as it was given (backup create)
	out, err := yaml.Marshal(map[string]*Text{"a": TextOf("x"), "b": {Env: "CPI_DESC_B"}})
	require.NoError(t, err)
	assert.Equal(t, "a: x\nb:\n    env: CPI_DESC_B\n", string(out))
}

// A description source can never name a secret (cpicli#94): the tenant
// shows the description to everyone and cpictl returns it unmasked. Only
// CPI_DESC_* variables, none that a secret of the file reads (also through
// a YAML alias), and no anchors or aliases in a description.
func TestCredentialDescriptionNeverASecret(t *testing.T) {
	t.Setenv("CPI_SECRET_USER_ERP", secret)
	t.Setenv("CPI_DESC_SHARED", secret)
	dir := t.TempDir()
	file := filepath.Join(dir, "credentials.yml")
	for name, doc := range map[string]string{
		"the secret's variable": `userCredentials:
  - {name: A, user: a, password: {env: CPI_SECRET_USER_ERP}, description: {env: CPI_SECRET_USER_ERP}}`,
		"any other variable": `userCredentials:
  - {name: A, user: a, password: {env: X}, description: {env: CPICTL_OAUTH_CLIENTSECRET}}`,
		"a variable a secret reads": `userCredentials:
  - {name: A, user: a, password: {env: CPI_DESC_SHARED}, description: {env: CPI_DESC_SHARED}}`,
		"a case variant of the variable (Windows reads it)": `userCredentials:
  - {name: A, user: a, password: {env: cpi_desc_shared}, description: {env: CPI_DESC_SHARED}}
keyPairs:
  - {alias: k, pkcs12: {env: Y}, password: {env: Cpi_Desc_Shared}}`,
		"a case variant in another section": `userCredentials:
  - {name: A, user: a, password: {env: X}, description: {env: CPI_DESC_SHARED}}
keyPairs:
  - {alias: k, pkcs12: {env: Y}, password: {env: Cpi_Desc_Shared}}`,
		"a secret elsewhere in the file": `userCredentials:
  - {name: A, user: a, password: {env: X}, description: {env: CPI_DESC_SHARED}}
keyPairs:
  - {alias: k, pkcs12: {env: CPI_DESC_SHARED}}`,
		"an alias of the secret": `userCredentials:
  - {name: A, user: a, password: &p {env: CPI_DESC_SHARED}, description: *p}`,
		"an anchor reused by the secret": `userCredentials:
  - {name: A, user: a, password: *d, description: &d {env: CPI_DESC_SHARED}}`,
		"a secret given by alias": `x: &s {env: CPI_DESC_SHARED}
userCredentials:
  - {name: A, user: a, password: *s, description: {env: CPI_DESC_SHARED}}`,
		"a secret's variable given by a scalar alias": `userCredentials:
  - {name: A, user: &v CPI_DESC_SHARED, password: {env: *v}, description: {env: CPI_DESC_SHARED}}`,
		"an aliased mapping key": `userCredentials:
  - {name: A, user: &k env, password: {*k : CPI_DESC_SHARED}, description: {env: CPI_DESC_SHARED}}`,
		"a merge key": `base: &b {password: {env: CPI_DESC_SHARED}}
userCredentials:
  - {<<: *b, name: A, user: a, description: {env: CPI_DESC_SHARED}}`,
		"an SSH passphrase": `userCredentials:
  - {name: A, user: a, password: {env: X}, description: {env: CPI_DESC_SHARED}}
sshKeys:
  - {alias: s, privateKey: {env: Y}, passphrase: {env: CPI_DESC_SHARED}}`,
		"a description variable given by a scalar alias": `userCredentials:
  - {name: A, user: &v CPI_DESC_SHARED, password: {env: X}, description: {env: *v}}`,
	} {
		require.NoError(t, os.WriteFile(file, []byte(doc+"\n"), 0o600))
		_, err := LoadCredentialsFile(file)
		require.Error(t, err, name)
		assert.Equal(t, exitcode.Usage, output.ExitCode(err), name)
		assert.NotContains(t, err.Error(), secret, name)
	}
	// anchors and aliases in a description are refused as such
	for _, doc := range []string{
		"userCredentials:\n  - {name: A, user: a, password: &p {env: X}, description: *p}\n",
		"userCredentials:\n  - {name: A, user: a, password: {env: X}, description: &d {env: CPI_DESC_OWN}}\n",
		"userCredentials:\n  - {name: A, user: &v CPI_DESC_OWN, password: {env: X}, description: {env: *v}}\n",
	} {
		require.NoError(t, os.WriteFile(file, []byte(doc), 0o600))
		_, err := LoadCredentialsFile(file)
		assert.ErrorContains(t, err, "anchor or alias", doc)
	}
	// a key given as an alias: a bare "*k :" would otherwise keep the tenant's
	// description instead of being refused as empty (cpicli#94)
	for _, doc := range []string{
		"userCredentials:\n  - {name: A, user: &k description, password: {env: X}, *k : }\n",
		"userCredentials:\n  - {name: A, user: &k description, password: {env: X}, *k : {env: CPI_DESC_OWN}}\n",
	} {
		require.NoError(t, os.WriteFile(file, []byte(doc), 0o600))
		_, err := LoadCredentialsFile(file)
		assert.ErrorContains(t, err, "a key cannot be a YAML alias", doc)
	}
	// a tagged key decodes to a field name the check would not see
	for _, doc := range []string{
		"userCredentials:\n  - {name: A, user: u, password: {env: X}, !!binary ZGVzY3JpcHRpb24= : }\n",
		"userCredentials:\n  - {name: A, user: u, password: {env: X}, !!binary ZGVzY3JpcHRpb24= : x}\n",
		"userCredentials:\n  - {name: A, user: u, password: {env: X}, !custom description : }\n",
		"userCredentials:\n  - {name: A, user: u, password: {env: X}, ? [description] : x}\n",
	} {
		require.NoError(t, os.WriteFile(file, []byte(doc), 0o600))
		_, err := LoadCredentialsFile(file)
		require.Error(t, err, doc)
		assert.Equal(t, exitcode.Usage, output.ExitCode(err), doc)
	}
	// a key tagged as text is still the text it reads, and a merge key works
	for _, doc := range []string{
		"userCredentials:\n  - {name: A, user: u, password: {env: X}, !!str description : }\n",
		"x: &b {description: }\nuserCredentials:\n  - {<<: *b, name: A, user: u, password: {env: X}}\n",
	} {
		require.NoError(t, os.WriteFile(file, []byte(doc), 0o600))
		_, err := LoadCredentialsFile(file)
		assert.Error(t, err, doc)
	}
	require.NoError(t, os.WriteFile(file, []byte("userCredentials:\n  - {name: A, user: u, password: {env: X}, !!str description : ok}\n"), 0o600))
	tagged, err := LoadCredentialsFile(file)
	require.NoError(t, err)
	assert.Equal(t, "ok", tagged.UserCredentials[0].Description.Value)

	// set directly (not from a file): still only CPI_DESC_*
	_, err = (&Text{Env: "CPI_SECRET_USER_ERP"}).Resolve("x")
	assert.Error(t, err)

	// and a CPI_DESC_* variable of its own is fine
	t.Setenv("CPI_DESC_OWN", "ERP technical user")
	require.NoError(t, os.WriteFile(file, []byte(`userCredentials:
  - {name: A, user: a, password: {env: CPI_SECRET_USER_ERP}, description: {env: CPI_DESC_OWN}}
`), 0o600))
	f, err := LoadCredentialsFile(file)
	require.NoError(t, err)
	mock := cpitest.NewTenant(t, nil)
	_, err = DeployCredential(mock.Executer(), f.UserCredentials[0], false)
	require.NoError(t, err)
	list, err := ListCredentials(mock.Executer(), "")
	require.NoError(t, err)
	out, _ := json.Marshal(list)
	assert.Contains(t, string(out), "ERP technical user")
	assert.NotContains(t, string(out), secret)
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

// checkSharedSources walks pointers, slices and structs only: a secret in a
// map or an interface field of the credentials file would go unchecked, so
// the file may hold none (cpicli#96).
func TestCredentialsFileHasNoUncheckedFields(t *testing.T) {
	seen := map[reflect.Type]bool{}
	var walk func(path string, typ reflect.Type)
	walk = func(path string, typ reflect.Type) {
		switch typ.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array:
			walk(path+"[]", typ.Elem())
		case reflect.Map, reflect.Interface, reflect.Func, reflect.Chan, reflect.UnsafePointer:
			t.Errorf("%s is a %s: checkSharedSources does not look inside it", path, typ.Kind())
		case reflect.Struct:
			if seen[typ] || typ == secretSourceType || typ == textType {
				return
			}
			seen[typ] = true
			for f := range typ.Fields() {
				if !f.IsExported() {
					if f.Tag.Get("yaml") != "" && f.Tag.Get("yaml") != "-" {
						t.Errorf("%s.%s is decoded but not exported: checkSharedSources does not look inside it", path, f.Name)
					}
					continue
				}
				walk(path+"."+f.Name, f.Type)
			}
		}
	}
	walk("CredentialsFile", reflect.TypeFor[CredentialsFile]())
	assert.True(t, seen[reflect.TypeFor[CredentialsFile]()])
}
