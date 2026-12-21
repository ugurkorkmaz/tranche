// Package openapi embeds the generated OpenAPI document for the API server.
package openapi

import _ "embed"

// Spec is the merged OpenAPI 2.0 document generated from the protobuf
// contracts. Regenerate it with "make proto-generate"; do not edit it by hand.
//
//go:embed tranche.swagger.json
var Spec []byte
