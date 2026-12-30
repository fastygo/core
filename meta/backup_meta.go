package meta

import (
	"context"
	"time"
)

// BackupView is a saved view as stored in a backup.
type BackupView struct {
	ID        string `json:"id"`
	UserID    string `json:"userId"`
	Resource  string `json:"resource"`
	Name      string `json:"name"`
	Query     string `json:"query"`
	Shared    bool   `json:"shared"`
	CreatedAt int64  `json:"createdAt"`
}

// BackupNotification is a notification as stored in a backup, including its read time.
type BackupNotification struct {
	UserID    string `json:"userId"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	URL       string `json:"url"`
	ReadAt    int64  `json:"readAt"`
	CreatedAt int64  `json:"createdAt"`
}

// AllViews lists every saved view of a tenant, private and shared.
func (s *Store) AllViews(ctx context.Context, tenantID string) ([]BackupView, error) {
	rows, err := s.query(ctx, `SELECT id, user_id, resource, name, query, shared, created_at FROM views WHERE tenant_id = ? ORDER BY created_at, id`, normTenant(tenantID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BackupView{}
	for rows.Next() {
		var v BackupView
		var sh int
		if err := rows.Scan(&v.ID, &v.UserID, &v.Resource, &v.Name, &v.Query, &sh, &v.CreatedAt); err != nil {
			return nil, err
		}
		v.Shared = sh == 1
		out = append(out, v)
	}
	return out, rows.Err()
}

// ReplaceViews replaces every saved view of a tenant.
func (s *Store) ReplaceViews(ctx context.Context, tenantID string, views []BackupView) error {
	tid := normTenant(tenantID)
	if _, err := s.exec(ctx, `DELETE FROM views WHERE tenant_id = ?`, tid); err != nil {
		return err
	}
	for _, v := range views {
		sh := 0
		if v.Shared {
			sh = 1
		}
		at := v.CreatedAt
		if at == 0 {
			at = time.Now().Unix()
		}
		if _, err := s.exec(ctx, `INSERT INTO views (id, tenant_id, user_id, resource, name, query, shared, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			v.ID, tid, v.UserID, v.Resource, v.Name, v.Query, sh, at); err != nil {
			return err
		}
	}
	return nil
}

// AllNotifications lists every notification of a tenant.
func (s *Store) AllNotifications(ctx context.Context, tenantID string) ([]BackupNotification, error) {
	rows, err := s.query(ctx, `SELECT user_id, title, body, url, read_at, created_at FROM notifications WHERE tenant_id = ? ORDER BY id`, normTenant(tenantID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BackupNotification{}
	for rows.Next() {
		var n BackupNotification
		if err := rows.Scan(&n.UserID, &n.Title, &n.Body, &n.URL, &n.ReadAt, &n.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// ReplaceNotifications replaces every notification of a tenant.
func (s *Store) ReplaceNotifications(ctx context.Context, tenantID string, items []BackupNotification) error {
	tid := normTenant(tenantID)
	if _, err := s.exec(ctx, `DELETE FROM notifications WHERE tenant_id = ?`, tid); err != nil {
		return err
	}
	for _, n := range items {
		if _, err := s.exec(ctx, `INSERT INTO notifications (tenant_id, user_id, title, body, url, read_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			tid, n.UserID, n.Title, n.Body, n.URL, n.ReadAt, n.CreatedAt); err != nil {
			return err
		}
	}
	return nil
}

// Profiles lists every profile.
func (s *Store) Profiles(ctx context.Context) ([]Profile, error) {
	rows, err := s.query(ctx, `SELECT username, display_name, email, locale, timezone FROM profiles ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Profile{}
	for rows.Next() {
		var p Profile
		if err := rows.Scan(&p.Username, &p.DisplayName, &p.Email, &p.Locale, &p.Timezone); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
