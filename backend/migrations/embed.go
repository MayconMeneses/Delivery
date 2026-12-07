// Package migrations embute os arquivos SQL versionados (goose).
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
