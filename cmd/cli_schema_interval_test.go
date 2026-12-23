package main

import (
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/polesen/datacow/internal/core/config"
)

func TestSchemaQueryIntervalFlag(t *testing.T) {
	newCmd := func() *cobra.Command {
		cmd := &cobra.Command{Use: "test"}
		cmd.Flags().Duration("schema-query-interval", 0, "")
		return cmd
	}

	t.Run("unset gives nil", func(t *testing.T) {
		got, err := schemaQueryIntervalFlag(newCmd())
		if err != nil {
			t.Fatalf("schemaQueryIntervalFlag: %v", err)
		}
		if got != nil {
			t.Fatalf("got %v, want nil", *got)
		}
	})

	t.Run("set gives the value", func(t *testing.T) {
		cmd := newCmd()
		if err := cmd.Flags().Set("schema-query-interval", "250ms"); err != nil {
			t.Fatalf("set flag: %v", err)
		}
		got, err := schemaQueryIntervalFlag(cmd)
		if err != nil {
			t.Fatalf("schemaQueryIntervalFlag: %v", err)
		}
		if got == nil || *got != 250*time.Millisecond {
			t.Fatalf("got %v, want 250ms", got)
		}
	})

	t.Run("explicit zero gives a zero pointer", func(t *testing.T) {
		cmd := newCmd()
		if err := cmd.Flags().Set("schema-query-interval", "0s"); err != nil {
			t.Fatalf("set flag: %v", err)
		}
		got, err := schemaQueryIntervalFlag(cmd)
		if err != nil {
			t.Fatalf("schemaQueryIntervalFlag: %v", err)
		}
		if got == nil || *got != 0 {
			t.Fatalf("got %v, want a pointer to 0", got)
		}
	})

	t.Run("negative gives usage error", func(t *testing.T) {
		cmd := newCmd()
		if err := cmd.Flags().Set("schema-query-interval", "-5ms"); err != nil {
			t.Fatalf("set flag: %v", err)
		}
		got, err := schemaQueryIntervalFlag(cmd)
		if err == nil {
			t.Fatal("expected an error for a negative interval")
		}
		if got != nil {
			t.Fatalf("got %v, want nil", *got)
		}
		if exitCode(err) != exitUsage {
			t.Errorf("exit code = %d, want %d", exitCode(err), exitUsage)
		}
		if !strings.Contains(err.Error(), "--schema-query-interval must be zero or greater") {
			t.Errorf("error = %q, want the flag named", err)
		}
	})
}

func TestResolveTargetSchemaQueryInterval(t *testing.T) {
	paced := 250 * time.Millisecond
	off := time.Duration(0)
	cfg := &config.Config{Datasources: []config.DatasourceConfig{
		{Name: "paced", ConnectionString: "sqlite:///a.db", SchemaQueryInterval: &paced},
		{Name: "off", ConnectionString: "sqlite:///b.db", SchemaQueryInterval: &off},
		{Name: "plain", ConnectionString: "sqlite:///c.db"},
	}}

	t.Run("named datasource carries its interval", func(t *testing.T) {
		got, err := resolveTarget(cfg, "", "paced")
		if err != nil {
			t.Fatalf("resolveTarget: %v", err)
		}
		if got.schemaQueryInterval == nil || *got.schemaQueryInterval != 250*time.Millisecond {
			t.Errorf("schemaQueryInterval = %v, want 250ms", got.schemaQueryInterval)
		}
	})

	t.Run("named datasource explicit zero is kept", func(t *testing.T) {
		got, err := resolveTarget(cfg, "", "off")
		if err != nil {
			t.Fatalf("resolveTarget: %v", err)
		}
		if got.schemaQueryInterval == nil || *got.schemaQueryInterval != 0 {
			t.Errorf("schemaQueryInterval = %v, want a pointer to 0", got.schemaQueryInterval)
		}
	})

	t.Run("named datasource without interval stays nil", func(t *testing.T) {
		got, err := resolveTarget(cfg, "", "plain")
		if err != nil {
			t.Fatalf("resolveTarget: %v", err)
		}
		if got.schemaQueryInterval != nil {
			t.Errorf("schemaQueryInterval = %v, want nil", *got.schemaQueryInterval)
		}
	})

	t.Run("connection string with named datasource carries its interval", func(t *testing.T) {
		got, err := resolveTarget(cfg, "sqlite:///explicit.db", "paced")
		if err != nil {
			t.Fatalf("resolveTarget: %v", err)
		}
		if got.schemaQueryInterval == nil || *got.schemaQueryInterval != 250*time.Millisecond {
			t.Errorf("schemaQueryInterval = %v, want 250ms", got.schemaQueryInterval)
		}
	})

	t.Run("connection string without a datasource stays nil", func(t *testing.T) {
		got, err := resolveTarget(cfg, "sqlite:///explicit.db", "")
		if err != nil {
			t.Fatalf("resolveTarget: %v", err)
		}
		if got.schemaQueryInterval != nil {
			t.Errorf("schemaQueryInterval = %v, want nil", *got.schemaQueryInterval)
		}
	})
}
