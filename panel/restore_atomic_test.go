package panel_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
)

func TestRestoreBackupAtomicRollbackOnMidRestoreFailure(t *testing.T) {
	c, p := setup(t, true)
	c.login("admin", "admin@123")

	// 1. Seed initial state BEFORE taking backup: deal-1 ("Before Backup") + custom role "backup-role".
	w, _ := c.do(http.MethodPost, "/admin/api/resources/sales/deals/records", map[string]any{
		"id": "deal-1",
		"data": map[string]any{
			"title":          "Before Backup",
			"amount":         100,
			"currency":       "USD",
			"pipeline":       "default",
			"stage":          "new",
			"status":         "open",
			"lastActivityAt": "2027-01-01T10:00:00Z",
		},
	})
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Fatalf("seed deal-1: %d %s", w.Code, w.Body.String())
	}

	w, _ = c.do(http.MethodPut, "/admin/api/roles/backup-only-role", map[string]any{
		"label":  "Backup Only Role",
		"grants": map[string][]string{"sales/deals": {"read"}},
	})
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Fatalf("create backup-only-role: %d %s", w.Code, w.Body.String())
	}

	// 2. Create backup.
	wBk, bkBody := c.do(http.MethodPost, "/admin/api/plugins/backups", nil)
	if wBk.Code != http.StatusOK && wBk.Code != http.StatusCreated {
		t.Fatalf("create backup: %d %s", wBk.Code, wBk.Body.String())
	}
	backupName, _ := bkBody["name"].(string)
	if backupName == "" {
		t.Fatalf("expected backup name in %v", bkBody)
	}

	// 3. Mutate state AFTER backup:
	//    - Modify deal-1 ("After Backup"), create deal-2 ("Post Backup Only").
	//    - Delete "backup-only-role" and create "live-only-role".
	w, _ = c.do(http.MethodPatch, "/admin/api/resources/sales/deals/records/deal-1", map[string]any{
		"version": 1,
		"data": map[string]any{
			"title":          "After Backup",
			"amount":         999,
			"currency":       "USD",
			"pipeline":       "default",
			"stage":          "won",
			"status":         "open",
			"lastActivityAt": "2027-01-01T12:00:00Z",
		},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("patch deal-1: %d %s", w.Code, w.Body.String())
	}
	w, _ = c.do(http.MethodPost, "/admin/api/resources/sales/deals/records", map[string]any{
		"id": "deal-2",
		"data": map[string]any{
			"title":          "Post Backup Only",
			"amount":         500,
			"currency":       "USD",
			"pipeline":       "default",
			"stage":          "new",
			"status":         "open",
			"lastActivityAt": "2027-01-01T12:00:00Z",
		},
	})
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Fatalf("create deal-2: %d %s", w.Code, w.Body.String())
	}
	w, _ = c.do(http.MethodDelete, "/admin/api/roles/backup-only-role", nil)
	if w.Code != http.StatusOK && w.Code != http.StatusNoContent {
		t.Fatalf("delete backup-only-role: %d %s", w.Code, w.Body.String())
	}
	w, _ = c.do(http.MethodPut, "/admin/api/roles/live-only-role", map[string]any{
		"label":  "Live Only Role",
		"grants": map[string][]string{"sales/deals": {"read"}},
	})
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Fatalf("create live-only-role: %d %s", w.Code, w.Body.String())
	}

	// 4. Inject a mid-restore failure at the very end (after datasets, roles, users, views,
	//    notifications, profiles, appSettings, and uploads have ALL been mutated!).
	injectedErr := errors.New("injected mid-restore failure")
	p.AddRestoreHook(func(_ context.Context) error {
		return injectedErr
	})

	err := p.RestoreBackup(context.Background(), backupName)
	if !errors.Is(err, injectedErr) {
		t.Fatalf("expected injected error, got %v", err)
	}

	// 5. Verify ZERO partial state: datasets and meta tables must match the exact pre-restore live state.
	wList, _ := c.do(http.MethodGet, "/admin/api/resources/sales/deals/records", nil)
	if wList.Code != http.StatusOK {
		t.Fatalf("list deals after rollback: %d %s", wList.Code, wList.Body.String())
	}
	var listBody struct {
		Total   int `json:"total"`
		Records []struct {
			ID   string         `json:"id"`
			Data map[string]any `json:"data"`
		} `json:"records"`
	}
	if err := json.Unmarshal(wList.Body.Bytes(), &listBody); err != nil {
		t.Fatalf("decode deals: %v", err)
	}
	if listBody.Total < 2 || len(listBody.Records) != listBody.Total {
		t.Fatalf("unexpected deals count after rollback: total=%d len=%d", listBody.Total, len(listBody.Records))
	}
	byID := map[string]map[string]any{}
	for _, r := range listBody.Records {
		byID[r.ID] = r.Data
	}
	if byID["deal-1"]["title"] != "After Backup" {
		t.Fatalf("deal-1 was not rolled back: got title=%v, want After Backup", byID["deal-1"]["title"])
	}
	if byID["deal-2"]["title"] != "Post Backup Only" {
		t.Fatalf("deal-2 was lost during failed restore rollback: got %+v", byID["deal-2"])
	}

	wRoles, _ := c.do(http.MethodGet, "/admin/api/roles", nil)
	if wRoles.Code != http.StatusOK {
		t.Fatalf("list roles after rollback: %d %s", wRoles.Code, wRoles.Body.String())
	}
	var rolesBody struct {
		Roles []struct {
			Name string `json:"name"`
		} `json:"roles"`
	}
	if err := json.Unmarshal(wRoles.Body.Bytes(), &rolesBody); err != nil {
		t.Fatalf("decode roles: %v", err)
	}
	hasBackupRole, hasLiveRole := false, false
	for _, r := range rolesBody.Roles {
		if r.Name == "backup-only-role" {
			hasBackupRole = true
		}
		if r.Name == "live-only-role" {
			hasLiveRole = true
		}
	}
	if hasBackupRole || !hasLiveRole {
		t.Fatalf("roles were not rolled back cleanly: hasBackupRole=%v hasLiveRole=%v", hasBackupRole, hasLiveRole)
	}
}
