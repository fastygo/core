package meta

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// UserDashboard is a user-built dashboard composed of registered widget keys ("dashboardId/widgetId").
type UserDashboard struct {
	ID        string    `json:"id"`
	TenantID  string    `json:"-"`
	Owner     string    `json:"owner"`
	Title     string    `json:"title"`
	Shared    bool      `json:"shared"`
	Widgets   []string  `json:"widgetKeys"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// PutUserDashboard creates or updates a user dashboard.
func (s *Store) PutUserDashboard(ctx context.Context, d UserDashboard) error {
	wb, err := json.Marshal(d.Widgets)
	if err != nil {
		return err
	}
	sh := 0
	if d.Shared {
		sh = 1
	}
	now := time.Now().UTC().Unix()
	created := d.CreatedAt.Unix()
	if created == 0 {
		created = now
	}
	_, err = s.exec(ctx, `INSERT INTO user_dashboards (id, tenant_id, owner, title, shared, widgets, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO UPDATE SET title = excluded.title, shared = excluded.shared, widgets = excluded.widgets, updated_at = excluded.updated_at`,
		d.ID, normTenant(d.TenantID), d.Owner, d.Title, sh, string(wb), created, now)
	return err
}

func scanUserDashboard(scan func(dest ...any) error) (UserDashboard, error) {
	var d UserDashboard
	var sh int
	var wb string
	var created, updated int64
	if err := scan(&d.ID, &d.TenantID, &d.Owner, &d.Title, &sh, &wb, &created, &updated); err != nil {
		return UserDashboard{}, err
	}
	d.Shared = sh == 1
	_ = json.Unmarshal([]byte(wb), &d.Widgets)
	if d.Widgets == nil {
		d.Widgets = []string{}
	}
	d.CreatedAt = time.Unix(created, 0).UTC()
	d.UpdatedAt = time.Unix(updated, 0).UTC()
	return d, nil
}

// ListUserDashboards lists user dashboards in a tenant owned by userID or shared.
func (s *Store) ListUserDashboards(ctx context.Context, tenantID, userID string) ([]UserDashboard, error) {
	rows, err := s.query(ctx, `SELECT id, tenant_id, owner, title, shared, widgets, created_at, updated_at FROM user_dashboards WHERE tenant_id = ? AND (owner = ? OR shared = 1) ORDER BY created_at ASC, id ASC`, normTenant(tenantID), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UserDashboard{}
	for rows.Next() {
		d, err := scanUserDashboard(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// GetUserDashboard returns one user dashboard in a tenant.
func (s *Store) GetUserDashboard(ctx context.Context, tenantID, id string) (UserDashboard, error) {
	row := s.queryRow(ctx, `SELECT id, tenant_id, owner, title, shared, widgets, created_at, updated_at FROM user_dashboards WHERE tenant_id = ? AND id = ?`, normTenant(tenantID), id)
	d, err := scanUserDashboard(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return UserDashboard{}, ErrNotFound
	}
	return d, err
}

// DeleteUserDashboard removes a user dashboard in a tenant.
func (s *Store) DeleteUserDashboard(ctx context.Context, tenantID, id string) error {
	res, err := s.exec(ctx, `DELETE FROM user_dashboards WHERE tenant_id = ? AND id = ?`, normTenant(tenantID), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
