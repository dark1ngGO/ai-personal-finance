package schema

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
)

type scanVersion func(...any) error

func (scan scanVersion) Scan(dest ...any) error { return scan(dest...) }

func TestCheck(t *testing.T) {
	readError := errors.New("history unavailable")
	for _, tc := range []struct {
		name    string
		version int64
		readErr error
		wantErr error
	}{
		{name: "expected", version: 1},
		{name: "baseline", wantErr: ErrUnexpectedVersion},
		{name: "later", version: 2, wantErr: ErrUnexpectedVersion},
		{name: "unavailable", readErr: readError, wantErr: readError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			version, err := Check(ctx, func(gotCtx context.Context, query string) pgx.Row {
				if gotCtx != ctx || query != currentVersion {
					t.Fatal("unexpected query or context")
				}
				return scanVersion(func(dest ...any) error {
					*dest[0].(*int64) = tc.version
					return tc.readErr
				})
			})
			if version != tc.version || !errors.Is(err, tc.wantErr) {
				t.Fatalf("Check returned (%d, %v), want (%d, %v)", version, err, tc.version, tc.wantErr)
			}
		})
	}
}
