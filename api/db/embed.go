// Package db embeds the goose SQL migrations.
package db

import "embed"

// FS contains the goose migration files, embedded into every binary so the
// API and worker can migrate without shipping SQL files.
//
//go:embed migrations/*.sql
var FS embed.FS
