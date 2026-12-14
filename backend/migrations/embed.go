package migrations

import "embed"

// SQL contains the released Goose migrations in version order by filename.
//
//go:embed *.sql
var SQL embed.FS
