// Package api guarda o contrato OpenAPI 3.1 da API HTTP, embutido no binário.
package api

import _ "embed"

//go:embed openapi.yaml
var OpenAPI []byte
