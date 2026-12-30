package meta

import "context"

// AddLegacyUpdatedColumnForTest adds an update timestamp to every legacy upload.
func AddLegacyUpdatedColumnForTest(ctx context.Context, s *Store, seconds int64) error {
	columnType := "INTEGER"
	if s.dialect == "postgres" {
		columnType = "BIGINT"
	}
	if _, err := s.exec(ctx, "ALTER TABLE uploads ADD COLUMN updated_at "+columnType); err != nil {
		return err
	}
	_, err := s.exec(ctx, "UPDATE uploads SET updated_at = ?", seconds)
	return err
}
