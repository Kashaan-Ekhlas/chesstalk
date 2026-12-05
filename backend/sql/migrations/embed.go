// Package migrations embeds the goose SQL migrations.
package migrations

import "embed"

// FS contains the goose migration files, embedded into every binary so the
// API and worker can migrate without shipping SQL files.
//
//go:embed *.sql
var FS embed.FS
