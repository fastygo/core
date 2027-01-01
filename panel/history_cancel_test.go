package panel_test

import (
	"bytes"
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/panel"
	_ "modernc.org/sqlite"
)

func historyFixture(t *testing.T) (*client, string, *bytes.Buffer) {
	t.Helper()
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	admin := domain.OfflinePrincipal{}
	if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: "sales", Name: "sales", EntityModel: salesModel(t)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctx, admin, "sales", "contacts", "c1", map[string]any{"name": "Anna"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "meta.db")
	m := openMeta(t, path)
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	c, _, _ := newTestPanel(t, svc, m, panel.Config{Dev: true, Media: st, Logger: logger})
	if code := c.login("admin", "admin@123"); code != 200 {
		t.Fatalf("login: %d", code)
	}
	return c, path, &logs
}

func historyRequest(c *client, ctx context.Context) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/admin/api/resources/sales/contacts/records/c1/history", nil).WithContext(ctx)
	req.AddCookie(c.cookie)
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	return rec
}

// A project-history request the browser aborted (fast navigation) is a cancellation: 499, no error log.
func TestHistoryClientCanceledIs499(t *testing.T) {
	c, _, logs := historyFixture(t)
	if rec := historyRequest(c, context.Background()); rec.Code != http.StatusOK {
		t.Fatalf("history before cancel: %d %s", rec.Code, rec.Body)
	}
	logs.Reset()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec := historyRequest(c, ctx)
	if rec.Code != 499 {
		t.Fatalf("canceled history: got %d %s, want 499", rec.Code, rec.Body)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("canceled history wrote a body: %s", rec.Body)
	}
	out := logs.String()
	if strings.Contains(out, "level=WARN") || strings.Contains(out, "level=ERROR") {
		t.Fatalf("canceled history logged as a failure: %s", out)
	}
}

// A real storage failure on the history route stays a 500.
func TestHistoryRealErrorStays500(t *testing.T) {
	c, path, _ := historyFixture(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("DROP TABLE record_history"); err != nil {
		t.Fatal(err)
	}
	rec := historyRequest(c, context.Background())
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("broken history: got %d %s, want 500", rec.Code, rec.Body)
	}
}
