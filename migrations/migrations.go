package migrations

import "embed"

const LatestVersion = 4

//go:embed *.sql
var Files embed.FS
