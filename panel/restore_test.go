package panel_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

func flat(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestBackupIncludesPanelDataAndRestores(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")
	if rec, _ := c.do("POST", "/admin/api/views", map[string]any{"resource": "sales/deals", "name": "Open deals", "query": "status=open"}); rec.Code >= 300 {
		t.Fatalf("view: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("PATCH", "/admin/api/profile", map[string]any{"timezone": "Europe/Moscow", "displayName": "Before"}); rec.Code >= 300 {
		t.Fatalf("profile: %d %s", rec.Code, rec.Body)
	}
	patchC1 := func(name string) {
		_, cur := c.do("GET", "/admin/api/resources/sales/contacts/records/c1", nil)
		if rec, _ := c.do("PATCH", "/admin/api/resources/sales/contacts/records/c1", map[string]any{"version": cur["record"].(map[string]any)["version"], "data": map[string]any{"name": name}}); rec.Code >= 300 {
			t.Fatalf("patch: %d %s", rec.Code, rec.Body)
		}
	}
	patchC1("Anna saved")
	if rec, _ := c.do("GET", "/admin/api/resources/sales/contacts/records/c1", nil); rec.Code >= 300 {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	rec, bk := c.do("POST", "/admin/api/plugins/backups", nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("backup: %d %s", rec.Code, rec.Body)
	}
	name := bk["name"].(string)
	rec, _ = c.do("GET", "/admin/api/plugins/backups/"+name, nil)
	for _, key := range []string{"\"views\"", "\"notifications\"", "\"profiles\"", "Open deals", "Europe/Moscow"} {
		if !strings.Contains(rec.Body.String(), key) {
			t.Fatalf("backup missing %s: %s", key, rec.Body)
		}
	}

	patchC1("Anna changed")
	c.do("POST", "/admin/api/resources/sales/contacts/records", map[string]any{"id": "c9", "data": map[string]any{"name": "Later"}})
	c.do("DELETE", "/admin/api/resources/sales/contacts/records/c2", nil)
	_, views := c.do("GET", "/admin/api/views?resource=sales/deals", nil)
	for _, v := range views["views"].([]any) {
		c.do("DELETE", "/admin/api/views/"+v.(map[string]any)["id"].(string), nil)
	}
	c.do("PATCH", "/admin/api/profile", map[string]any{"timezone": "UTC", "displayName": "After"})

	if rec, _ := c.do("POST", "/admin/api/plugins/backups/"+name+"/restore", nil); rec.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	_, one := c.do("GET", "/admin/api/resources/sales/contacts/records/c1", nil)
	if !strings.Contains(flat(one), "Anna saved") {
		t.Fatalf("c1 not restored: %v", one)
	}
	if rec, _ := c.do("GET", "/admin/api/resources/sales/contacts/records/c9", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("record created after backup still present: %d", rec.Code)
	}
	if rec, _ := c.do("GET", "/admin/api/resources/sales/contacts/records/c2", nil); rec.Code != http.StatusOK {
		t.Fatalf("record deleted after backup not restored: %d %s", rec.Code, rec.Body)
	}
	_, views = c.do("GET", "/admin/api/views?resource=sales/deals", nil)
	if !strings.Contains(flat(views), "Open deals") {
		t.Fatalf("views not restored: %v", views)
	}
	_, prof := c.do("GET", "/admin/api/profile", nil)
	if !strings.Contains(flat(prof), "Europe/Moscow") {
		t.Fatalf("profile not restored: %v", prof)
	}
	if rec, _ := c.do("POST", "/admin/api/plugins/backups/missing.json/restore", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing backup restore: %d", rec.Code)
	}
}

func TestBackupIncludesMediaUploadsAndRestoresOnFreshInstall(t *testing.T) {
	ctx := context.Background()
	dir1 := t.TempDir()
	st1 := openCore(t)
	svc1 := service.NewCoreService(st1, st1, st1, st1, st1)
	admin := domain.OfflinePrincipal{}
	if _, err := svc1.CreateDataset(ctx, admin, domain.Dataset{ID: "sales", Name: "sales", EntityModel: salesModel(t)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc1.CreateRecord(ctx, admin, "sales", "contacts", "c1", map[string]any{"name": "Anna", "company": "Acme"}); err != nil {
		t.Fatal(err)
	}
	m1 := openMeta(t, ":memory:")
	c1, _, _ := newTestPanel(t, svc1, m1, panel.Config{Dev: true, DataDir: dir1, Media: st1})
	c1.login("admin", "admin@123")

	// Upload a file on install 1.
	payload := "Probe file fresh-install-roundtrip end"
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "audit-note.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte(payload))
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/admin/api/uploads", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(c1.cookie)
	req.Header.Set("X-CSRF-Token", c1.csrf)
	rw := httptest.NewRecorder()
	c1.h.ServeHTTP(rw, req)
	if rw.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rw.Code, rw.Body.String())
	}
	var up map[string]any
	_ = json.Unmarshal(rw.Body.Bytes(), &up)
	digest := up["digest"].(string)

	// Create backup on install 1 and inspect it.
	rec, bk := c1.do("POST", "/admin/api/plugins/backups", nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("backup: %d %s", rec.Code, rec.Body)
	}
	name := bk["name"].(string)
	dl, _ := c1.do("GET", "/admin/api/plugins/backups/"+name, nil)
	if dl.Code != http.StatusOK {
		t.Fatalf("download backup: %d %s", dl.Code, dl.Body)
	}
	rawBackup := dl.Body.Bytes()
	if !strings.Contains(string(rawBackup), "audit-note.txt") || !strings.Contains(string(rawBackup), base64.StdEncoding.EncodeToString([]byte(payload))) {
		t.Fatalf("backup missing media filename or content: %s", string(rawBackup))
	}

	// Install 2: completely fresh stores, fresh data dir, only the copied backup file in backups/.
	dir2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir2, "backups"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir2, "backups", name), rawBackup, 0o640); err != nil {
		t.Fatal(err)
	}
	st2 := openCore(t)
	svc2 := service.NewCoreService(st2, st2, st2, st2, st2)
	if _, err := svc2.CreateDataset(ctx, admin, domain.Dataset{ID: "sales", Name: "sales", EntityModel: salesModel(t)}); err != nil {
		t.Fatal(err)
	}
	m2 := openMeta(t, ":memory:")
	c2, _, _ := newTestPanel(t, svc2, m2, panel.Config{Dev: true, DataDir: dir2, Media: st2})
	c2.login("admin", "admin@123")

	// Fresh install discovers and lists the copied backup.
	listRec, listOut := c2.do("GET", "/admin/api/plugins/backups", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("fresh list backups: %d %s", listRec.Code, listRec.Body)
	}
	if items, _ := listOut["backups"].([]any); len(items) != 1 {
		t.Fatalf("expected 1 discovered backup on fresh install, got %v", listOut["backups"])
	}

	// Restore succeeds on fresh install.
	if rRec, _ := c2.do("POST", "/admin/api/plugins/backups/"+name+"/restore", nil); rRec.Code != http.StatusOK {
		t.Fatalf("fresh restore: %d %s", rRec.Code, rRec.Body)
	}

	// Contact and uploaded file content are both restored.
	cRec, cOut := c2.do("GET", "/admin/api/resources/sales/contacts/records/c1", nil)
	if cRec.Code != http.StatusOK || !strings.Contains(flat(cOut), "Anna") {
		t.Fatalf("contact not restored on fresh install: %d %v", cRec.Code, cOut)
	}
	fRec, _ := c2.do("GET", "/admin/api/uploads/"+digest, nil)
	if fRec.Code != http.StatusOK || fRec.Body.String() != payload {
		t.Fatalf("upload content not restored on fresh install: %d %q", fRec.Code, fRec.Body.String())
	}
	medRec, _ := c2.do("GET", "/admin/api/uploads", nil)
	if medRec.Code != http.StatusOK || !strings.Contains(medRec.Body.String(), "audit-note.txt") {
		t.Fatalf("media listing missing restored file: %d %s", medRec.Code, medRec.Body.String())
	}

	// Tampered backup is rejected with 422 due to checksum mismatch.
	tampered := strings.Replace(string(rawBackup), "Anna", "Mallory", 1)
	if err := os.WriteFile(filepath.Join(dir2, "backups", "tampered.json"), []byte(tampered), 0o640); err != nil {
		t.Fatal(err)
	}
	if badRec, _ := c2.do("POST", "/admin/api/plugins/backups/tampered.json/restore", nil); badRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("tampered backup should fail with 422, got %d %s", badRec.Code, badRec.Body)
	}
}

func TestBackupCrossTenantIsolation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	for _, ds := range []string{"acme", "beta"} {
		if _, err := svc.CreateDataset(ctx, domain.OfflinePrincipal{}, domain.Dataset{ID: ds, Name: ds, EntityModel: salesModel(t)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.CreateRecord(ctx, domain.OfflinePrincipal{}, "acme", "contacts", "c1", map[string]any{"name": "AcmeSecret", "company": "Acme"}); err != nil {
		t.Fatal(err)
	}
	m := openMeta(t, ":memory:")
	c, _, _ := newTestPanel(t, svc, m, panel.Config{
		Dev: true, DataDir: dir, Media: st,
		Datasets: []string{"acme", "beta"},
		Tenancy: &panel.Tenancy{
			Label: "Company",
			Of: func(_ context.Context, _ meta.Session) []panel.Tenant {
				return []panel.Tenant{
					{ID: "acme", Name: "Acme", Datasets: []string{"acme"}},
					{ID: "beta", Name: "Beta", Datasets: []string{"beta"}},
				}
			},
		},
	})
	c.login("admin", "admin@123")
	if rec, _ := c.do("POST", "/admin/api/tenant", map[string]any{"id": "acme"}); rec.Code != http.StatusOK {
		t.Fatalf("switch acme: %d %s", rec.Code, rec.Body)
	}

	rec, bk := c.do("POST", "/admin/api/plugins/backups", nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("acme backup: %d %s", rec.Code, rec.Body)
	}
	name := bk["name"].(string)

	// Switch to beta: acme's backup must not be listed, downloadable, or restorable.
	if rec, _ := c.do("POST", "/admin/api/tenant", map[string]any{"id": "beta"}); rec.Code != http.StatusOK {
		t.Fatalf("switch beta: %d %s", rec.Code, rec.Body)
	}
	if lRec, lOut := c.do("GET", "/admin/api/plugins/backups", nil); lRec.Code != http.StatusOK {
		t.Fatalf("beta list: %d", lRec.Code)
	} else if items, _ := lOut["backups"].([]any); len(items) != 0 {
		t.Fatalf("beta should not see acme backup, got %v", items)
	}
	if dRec, _ := c.do("GET", "/admin/api/plugins/backups/"+name, nil); dRec.Code != http.StatusNotFound {
		t.Fatalf("beta download acme backup: want 404, got %d", dRec.Code)
	}
	if rRec, _ := c.do("POST", "/admin/api/plugins/backups/"+name+"/restore", nil); rRec.Code != http.StatusNotFound {
		t.Fatalf("beta restore acme backup: want 404, got %d %s", rRec.Code, rRec.Body)
	}
}
