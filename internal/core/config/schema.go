package config

import _ "embed"

//go:embed config.schema.json
var schemaJSON []byte

// SchemaJSON returns the embedded JSON Schema for the datacow config file.
func SchemaJSON() []byte {
	return append([]byte(nil), schemaJSON...)
}
