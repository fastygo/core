package appkit

import (
	"context"
	"database/sql"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/store/sqlstore"
)

// SQLStore is the subset of the SQL store that appkit and its modules use.
// Callers depend on this interface instead of the concrete *sqlstore.Store.
type SQLStore interface {
	DB() *sql.DB
	Dialect() sqlstore.Dialect
	ListIndexes(ctx context.Context, datasetID string) ([]domain.IndexSpec, error)
	RecordIdempotency(ctx context.Context, datasetID, key, recordID string) (string, bool, error)
}

func asSQLStore(st any) SQLStore {
	if s, ok := st.(SQLStore); ok {
		return s
	}
	return nil
}
