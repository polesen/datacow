package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/polesen/datacow/internal/core/config"
)

func TestSave_WritesPrivateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "datacow.yaml")
	cfg := &config.Config{Datasources: []config.DatasourceConfig{{
		Name:             "prod",
		ConnectionString: "postgres://datacow:sup3rsecret@db.internal/app",
	}}}

	if err := os.WriteFile(path, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatalf("save: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("mode = %04o, want 0600", got)
	}

	loaded, err := config.Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if loaded.Datasources[0].ConnectionString != cfg.Datasources[0].ConnectionString {
		t.Fatal("save did not preserve the connection string")
	}
}

// Saving a perspective rewrites the whole file, which used to downgrade a
// 0600 config to 0644 with the password still inside.
func TestAppendPerspective_KeepsPrivateMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "datacow.yaml")
	original := "datasources:\n  - name: prod\n    connection_string: postgres://datacow:sup3rsecret@db.internal/app\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}

	p := config.PerspectiveConfig{Name: "mine"}
	if err := config.AppendPerspective(path, "prod", "orders", p); err != nil {
		t.Fatalf("append perspective: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("mode = %04o, want 0600", got)
	}
}
