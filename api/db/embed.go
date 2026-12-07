// Package db embeds the goose SQL migrations.
package db

import (
	"embed"
	"fmt"
	"io/fs"
)

//go:embed migrations/*.sql
var embedded embed.FS

// FS is the migration filesystem rooted at the migrations directory, so goose
// sees the SQL files directly. It is built once at startup from the embedded
// files; a failure would mean a build-time mistake, so it panics rather than
// silently serving a service that cannot migrate.
var FS = mustSub(embedded, "migrations")

func mustSub(fsys fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(fsys, dir)
	if err != nil {
		panic(fmt.Sprintf("db: embedded %s: %v", dir, err))
	}
	return sub
}
