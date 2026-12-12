package config_test

import (
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/config"
)

func TestLoad_CredentialFields(t *testing.T) {
	path := writeFile(t, t.TempDir(), "datacow.yaml", `
datasources:
  - name: prod
    connection_string: postgres://datacow@db.internal/app
    password_env: PROD_DB_PASSWORD
`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := cfg.Datasources[0].PasswordEnv; got != "PROD_DB_PASSWORD" {
		t.Fatalf("password_env = %q", got)
	}
}

func TestLoad_RejectsMultipleCredentialSources(t *testing.T) {
	cases := []string{
		"password_env: A\n    password_file: /tmp/x",
		"password_env: A\n    credential_helper: [cat]",
		"password_file: /tmp/x\n    credential_helper: [cat]",
		"password_env: A\n    password_keyring: datacow/prod",
		"password_keyring: datacow/prod\n    credential_helper: [cat]",
	}
	for _, fields := range cases {
		path := writeFile(t, t.TempDir(), "datacow.yaml", `
datasources:
  - name: prod
    connection_string: postgres://datacow@db/app
    `+fields+"\n")
		_, err := config.Load(path)
		if err == nil {
			t.Fatalf("expected a validation error for %q", fields)
		}
		if !strings.Contains(err.Error(), "mutually exclusive") {
			t.Fatalf("error does not explain the rule: %v", err)
		}
		if !strings.Contains(err.Error(), "prod") {
			t.Fatalf("error does not name the datasource: %v", err)
		}
	}
}

func TestLoad_RejectsBadKeyringKey(t *testing.T) {
	for _, key := range []string{"datacow", "/account", "service/"} {
		path := writeFile(t, t.TempDir(), "datacow.yaml", `
datasources:
  - name: prod
    connection_string: postgres://datacow@db/app
    password_keyring: "`+key+`"
`)
		_, err := config.Load(path)
		if err == nil || !strings.Contains(err.Error(), "service/account") {
			t.Fatalf("password_keyring %q: expected a shape error, got %v", key, err)
		}
	}
}

func TestLoad_RejectsEmptyHelperCommand(t *testing.T) {
	path := writeFile(t, t.TempDir(), "datacow.yaml", `
datasources:
  - name: prod
    connection_string: postgres://datacow@db/app
    credential_helper: ["", "read"]
`)
	_, err := config.Load(path)
	if err == nil || !strings.Contains(err.Error(), "credential_helper") {
		t.Fatalf("expected a credential_helper error, got %v", err)
	}
}
