// Package migrations embeds the goose SQL migrations so the migrate command
// and the integration tests apply exactly the files in this folder.
package migrations

import "embed"

// FS holds every *.sql migration in this directory.
//
//go:embed *.sql
var FS embed.FS
