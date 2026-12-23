package tui

import (
	"testing"
	"time"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/db"
)

func TestSchemaQueryIntervalFor(t *testing.T) {
	paced := 250 * time.Millisecond
	flagValue := 5 * time.Millisecond
	zero := time.Duration(0)
	off := time.Duration(0)

	tests := []struct {
		name string
		cfg  Config
		want time.Duration
	}{
		{
			name: "flag beats datasource",
			cfg: Config{
				SchemaQueryInterval: &flagValue,
				Datasources: []config.DatasourceConfig{
					{Name: "prod", ConnectionString: "sqlite:///tmp/app.db", SchemaQueryInterval: &paced},
				},
			},
			want: 5 * time.Millisecond,
		},
		{
			name: "datasource beats default",
			cfg: Config{
				Datasources: []config.DatasourceConfig{
					{Name: "prod", ConnectionString: "sqlite:///tmp/app.db", SchemaQueryInterval: &paced},
				},
			},
			want: 250 * time.Millisecond,
		},
		{
			name: "explicit flag zero disables",
			cfg: Config{
				SchemaQueryInterval: &zero,
				Datasources: []config.DatasourceConfig{
					{Name: "prod", ConnectionString: "sqlite:///tmp/app.db", SchemaQueryInterval: &paced},
				},
			},
			want: 0,
		},
		{
			name: "datasource zero disables",
			cfg: Config{
				Datasources: []config.DatasourceConfig{
					{Name: "prod", ConnectionString: "sqlite:///tmp/app.db", SchemaQueryInterval: &off},
				},
			},
			want: 0,
		},
		{
			name: "unset uses default",
			cfg:  Config{},
			want: db.DefaultSchemaQueryInterval,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := &App{cfg: tt.cfg}
			if got := a.schemaQueryIntervalFor("prod"); got != tt.want {
				t.Errorf("schemaQueryIntervalFor(prod) = %v, want %v", got, tt.want)
			}
		})
	}
}
