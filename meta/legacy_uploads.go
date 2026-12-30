package meta

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

// LegacyUpload is a legacy upload with its original timestamps and position in the tenant's media list.
type LegacyUpload struct {
	UploadMeta
	UpdatedAt time.Time
	// Order is the one-based position in the legacy media list of the upload's tenant.
	Order int
}

func legacyTime(v any) (time.Time, error) {
	switch x := v.(type) {
	case int64:
		return time.Unix(x, 0).UTC(), nil
	case int32:
		return time.Unix(int64(x), 0).UTC(), nil
	case int:
		return time.Unix(int64(x), 0).UTC(), nil
	case time.Time:
		return x.UTC(), nil
	case []byte:
		return legacyTime(string(x))
	case string:
		if n, err := strconv.ParseInt(x, 10, 64); err == nil {
			return time.Unix(n, 0).UTC(), nil
		}
		t, err := time.Parse(time.RFC3339Nano, x)
		return t.UTC(), err
	}
	return time.Time{}, fmt.Errorf("meta: unsupported legacy upload timestamp %T", v)
}

// LegacyUploadsForMigration returns legacy uploads with their original timestamps and list order.
// The standard legacy table has no updated_at column; then created_at is also the update time.
func (s *Store) LegacyUploadsForMigration(ctx context.Context) ([]LegacyUpload, error) {
	probeQuery := "SELECT COUNT(*) FROM pragma_table_info('uploads') WHERE name = 'updated_at'"
	args := []any{}
	if s.dialect == "postgres" {
		probeQuery = "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = $1 AND column_name = 'updated_at'"
		args = append(args, s.prefix+"uploads")
	}
	var hasUpdated int
	if err := s.db.QueryRowContext(ctx, probeQuery, args...).Scan(&hasUpdated); err != nil {
		return nil, err
	}
	updated := "created_at"
	if hasUpdated > 0 {
		updated = "updated_at"
	}
	rows, err := s.query(ctx, `SELECT tenant_id, digest, name, mime, image, size, uploaded_by, created_at, `+updated+` FROM uploads ORDER BY tenant_id, created_at, digest`)
	if err != nil {
		return nil, err
	}
	var out []LegacyUpload
	type key struct{ tenant, digest string }
	index := map[key]int{}
	var tenants []string
	seen := map[string]bool{}
	for rows.Next() {
		var u LegacyUpload
		var img int
		var created, changed any
		if err := rows.Scan(&u.TenantID, &u.Digest, &u.Name, &u.MIME, &img, &u.Size, &u.UploadedBy, &created, &changed); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if u.CreatedAt, err = legacyTime(created); err != nil {
			_ = rows.Close()
			return nil, err
		}
		u.UpdatedAt = u.CreatedAt
		if changed != nil {
			if u.UpdatedAt, err = legacyTime(changed); err != nil {
				_ = rows.Close()
				return nil, err
			}
		}
		u.Image = img == 1
		index[key{u.TenantID, u.Digest}] = len(out)
		if !seen[u.TenantID] {
			seen[u.TenantID] = true
			tenants = append(tenants, u.TenantID)
		}
		out = append(out, u)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}

	// Read the original list order. Legacy timestamps have second precision, so the database
	// determined the order of uploads made within the same second.
	for _, tenant := range tenants {
		order := 0
		for _, limit := range []string{" LIMIT 200", ""} {
			rows, err := s.query(ctx, `SELECT digest FROM uploads WHERE tenant_id = ? ORDER BY created_at DESC`+limit, tenant)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var digest string
				if err := rows.Scan(&digest); err != nil {
					_ = rows.Close()
					return nil, err
				}
				i := index[key{tenant, digest}]
				if out[i].Order == 0 {
					order++
					out[i].Order = order
				}
			}
			err = rows.Err()
			_ = rows.Close()
			if err != nil {
				return nil, err
			}
		}
	}
	for i := range out {
		out[i].TenantID = normTenant(out[i].TenantID)
	}
	return out, nil
}
