// Package spec embeds the GACP JSON Schemas so the files in this directory
// remain the single source of truth for both the specification and the client.
package spec

import _ "embed"

// MessageSchema is message.schema.json (spec section 5).
//
//go:embed message.schema.json
var MessageSchema []byte

// RegistrySchema is registry.schema.json (spec sections 6.6 and 6.7).
//
//go:embed registry.schema.json
var RegistrySchema []byte
