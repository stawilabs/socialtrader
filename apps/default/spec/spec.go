// Package spec embeds the OpenAPI document buf generates from proto/.
package spec

import _ "embed"

// OpenAPI is the generated socialtrader.openapi.yaml, served at /openapi.yaml.
//
//go:embed socialtrader.openapi.yaml
var OpenAPI []byte
