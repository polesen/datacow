package db

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
)

// ServerInfoProvider is an optional interface drivers can implement to return
// information the database server reports about itself. Callers must
// type-assert the Client to ServerInfoProvider before calling.
type ServerInfoProvider interface {
	ServerInfo(ctx context.Context) (ServerInfo, error)
}

type ServerSettingScope string

const (
	SettingScopeGlobal   ServerSettingScope = "global"
	SettingScopeServer   ServerSettingScope = "server"
	SettingScopeCompile  ServerSettingScope = "compile"
	SettingScopeDatabase ServerSettingScope = "database"
)

type ServerExtension struct {
	Name        string
	Version     string
	Description string
}

type ServerSetting struct {
	Name  string
	Value string
	Unit  string
	Scope ServerSettingScope
}

// ServerInfo describes a database server as it reports itself. An empty
// string field means unknown or not applicable for this driver. Extensions
// means installed extensions on PostgreSQL, non-disabled engines and active
// plugins on MySQL, and virtual-table modules on SQLite.
type ServerInfo struct {
	Version        string
	Variant        string
	Database       string
	CurrentUser    string
	Encoding       string
	Collation      string
	TimeZone       string
	SystemTimeZone string
	Extensions     []ServerExtension
	Settings       []ServerSetting
}

// Summary returns a short one-line description of the server for surfaces
// that do not show the full ServerInfo, such as MCP tool descriptions and
// CLI output. It is empty when nothing is known. It never includes
// CurrentUser or any setting values, so paths, hosts, and credential-like
// values in settings cannot leak through it. A Database that is a file
// path (SQLite) contributes only its base name.
func (s ServerInfo) Summary() string {
	var parts []string

	product := summaryField(s.Variant)
	if v := summaryField(s.Version); v != "" {
		if product != "" {
			product += " " + v
		} else {
			product = v
		}
	}
	if product != "" {
		parts = append(parts, product)
	}
	if dbName := summaryDatabaseName(s.Database); dbName != "" {
		parts = append(parts, "database "+dbName)
	}
	if tz := summaryField(s.TimeZone); tz != "" && !strings.EqualFold(tz, "SYSTEM") {
		parts = append(parts, "timezone "+tz)
	} else if tz := summaryField(s.SystemTimeZone); tz != "" {
		parts = append(parts, "timezone "+tz)
	}
	if enc := summaryField(s.Encoding); enc != "" {
		parts = append(parts, "encoding "+enc)
	}
	head := strings.Join(parts, ", ")
	if names := summaryExtensions(s.Extensions); names != "" {
		if head != "" {
			return head + "; extensions: " + names
		}
		return "extensions: " + names
	}
	return head
}

func summaryDatabaseName(database string) string {
	name := strings.TrimSpace(database)
	if name == "" {
		return ""
	}
	if strings.ContainsAny(name, `/\`) {
		base := path.Base(strings.ReplaceAll(name, `\`, "/"))
		if base == "." || base == "/" {
			return ""
		}
		return summaryField(base)
	}
	return summaryField(name)
}

// summaryField collapses whitespace runs so a server-reported value cannot
// break the one-line summary.
func summaryField(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

const summaryExtensionCap = 8

func summaryExtensions(extensions []ServerExtension) string {
	names := make([]string, 0, len(extensions))
	for _, ext := range extensions {
		if name := summaryField(ext.Name); name != "" {
			names = append(names, name)
		}
	}
	if len(names) > summaryExtensionCap {
		extra := len(names) - summaryExtensionCap
		names = append(names[:summaryExtensionCap], fmt.Sprintf("+%d more", extra))
	}
	return strings.Join(names, ", ")
}

// serverSettingValue renders a driver-reported setting value as a string.
func serverSettingValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	default:
		return fmt.Sprint(x)
	}
}

func sortServerSettings(settings []ServerSetting) {
	slices.SortFunc(settings, func(a, b ServerSetting) int {
		return strings.Compare(a.Name, b.Name)
	})
}

func sortServerExtensions(extensions []ServerExtension) {
	slices.SortFunc(extensions, func(a, b ServerExtension) int {
		return strings.Compare(a.Name, b.Name)
	})
}
