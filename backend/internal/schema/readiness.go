// Package schema checks compatibility with the deployed database schema.
package schema

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

const ExpectedVersion int64 = 1

var ErrUnexpectedVersion = errors.New("unexpected schema version")

// Goose Provider v3.26.0 inserts a row on Up and deletes it on Down.
// Resolve the latest record per version before filtering applied versions so
// a retained rollback record also takes precedence over an earlier Up.
const currentVersion = `
SELECT COALESCE(MAX(version_id), 0)
FROM (
	SELECT DISTINCT ON (version_id) version_id, is_applied
	FROM goose_db_version
	ORDER BY version_id, id DESC
) AS latest
WHERE is_applied`

func Check(ctx context.Context, query func(context.Context, string) pgx.Row) (int64, error) {
	var version int64
	if err := query(ctx, currentVersion).Scan(&version); err != nil {
		return 0, err
	}
	if version != ExpectedVersion {
		return version, ErrUnexpectedVersion
	}
	return version, nil
}
