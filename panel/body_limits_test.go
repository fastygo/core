package panel_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/panel"
)

func setupBodyLimits(t *testing.T, cfg panel.Config) *client {
	t.Helper()
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	if _, err := svc.CreateDataset(ctx, domain.OfflinePrincipal{}, domain.Dataset{ID: "sales", Name: "sales", EntityModel: salesModel(t)}); err != nil {
		t.Fatal(err)
	}
	m := openMeta(t, ":memory:")
	cfg.Dev = true
	cfg.Media = st
	c, _, _ := newTestPanel(t, svc, m, cfg)
	if code := c.login("admin", "admin@123"); code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}
	return c
}

// postRaw sends a JSON body without going through the client's helpers.
func postRaw(c *client, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for _, ck := range c.cookies {
		if ck != nil && ck.MaxAge >= 0 && ck.Value != "" {
			req.AddCookie(ck)
		}
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	return rec
}

func bigJSON(n int) string {
	b, _ := json.Marshal(map[string]string{"markdown": strings.Repeat("a", n)})
	return string(b)
}

func TestRequestBodyLimit(t *testing.T) {
	c := setupBodyLimits(t, panel.Config{MaxRequestBytes: 64 << 10})
	if rec := postRaw(c, "/admin/api/markdown/preview", bigJSON(1024)); rec.Code != http.StatusOK {
		t.Fatalf("small body: %d %s", rec.Code, rec.Body.String())
	}
	rec := postRaw(c, "/admin/api/markdown/preview", bigJSON(128<<10))
	if rec.Code != http.StatusRequestEntityTooLarge && rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized body: got %d, want 413 or 400; %s", rec.Code, rec.Body.String())
	}
	t.Logf("oversized JSON body answered %d %s", rec.Code, strings.TrimSpace(rec.Body.String()))

	// Chunked body without Content-Length is capped too.
	req := httptest.NewRequest(http.MethodPost, "/admin/api/markdown/preview", bytes.NewReader([]byte(bigJSON(128<<10))))
	req.ContentLength = -1
	req.Header.Set("Content-Type", "application/json")
	for _, ck := range c.cookies {
		req.AddCookie(ck)
	}
	req.Header.Set("X-CSRF-Token", c.csrf)
	rec = httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatal("oversized chunked body was accepted")
	}
}

func TestDefaultRequestBodyLimitIsOneMiB(t *testing.T) {
	c := setupBodyLimits(t, panel.Config{})
	if rec := postRaw(c, "/admin/api/markdown/preview", bigJSON(2<<20)); rec.Code == http.StatusOK {
		t.Fatal("2 MiB JSON body accepted with the default 1 MiB limit")
	}
	if rec := postRaw(c, "/admin/api/markdown/preview", bigJSON(512<<10)); rec.Code != http.StatusOK {
		t.Fatalf("512 KiB body: %d", rec.Code)
	}
}

func TestUploadIsNotCappedByRequestLimit(t *testing.T) {
	c := setupBodyLimits(t, panel.Config{MaxRequestBytes: 4 << 10})
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "big.txt")
	_, _ = fw.Write(bytes.Repeat([]byte("x"), 64<<10))
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/admin/api/uploads", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	for _, ck := range c.cookies {
		req.AddCookie(ck)
	}
	req.Header.Set("X-CSRF-Token", c.csrf)
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("upload larger than MaxRequestBytes: %d %s", rec.Code, rec.Body.String())
	}
}

func postCSV(c *client, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/admin/api/resources/sales/contacts/import.csv", strings.NewReader(body))
	req.Header.Set("Content-Type", "text/csv")
	for _, ck := range c.cookies {
		if ck != nil && ck.MaxAge >= 0 && ck.Value != "" {
			req.AddCookie(ck)
		}
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	return rec
}

func TestCSVImportUsesSnapshotLimit(t *testing.T) {
	csvBody := "name,company\n" + strings.Repeat("Alice,Beta\n", 400) // about 4 KiB
	// Larger than MaxRequestBytes, smaller than MaxSnapshotBytes: accepted.
	c := setupBodyLimits(t, panel.Config{MaxRequestBytes: 1 << 10, MaxSnapshotBytes: 1 << 20})
	if rec := postCSV(c, csvBody); rec.Code != http.StatusOK {
		t.Fatalf("CSV import above the request limit: %d %s", rec.Code, rec.Body.String())
	}
	// Larger than MaxSnapshotBytes: rejected.
	c = setupBodyLimits(t, panel.Config{MaxRequestBytes: 1 << 20, MaxSnapshotBytes: 1 << 10})
	if rec := postCSV(c, csvBody); rec.Code == http.StatusOK {
		t.Fatalf("CSV import above MaxSnapshotBytes was accepted: %s", rec.Body.String())
	}
}

type blockingBody struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
	rest    io.Reader
}

func (b *blockingBody) Read(p []byte) (int, error) {
	b.once.Do(func() { close(b.started) })
	<-b.release
	return b.rest.Read(p)
}

func TestCSVImportConcurrencyLimit(t *testing.T) {
	c := setupBodyLimits(t, panel.Config{MaxSnapshotImports: 1})
	body := &blockingBody{started: make(chan struct{}), release: make(chan struct{}), rest: strings.NewReader("name,company\nAlice,Beta\n")}
	req := httptest.NewRequest(http.MethodPost, "/admin/api/resources/sales/contacts/import.csv", body)
	req.Header.Set("Content-Type", "text/csv")
	for _, ck := range c.cookies {
		if ck != nil && ck.MaxAge >= 0 && ck.Value != "" {
			req.AddCookie(ck)
		}
	}
	req.Header.Set("X-CSRF-Token", c.csrf)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		c.h.ServeHTTP(rec, req)
		done <- rec
	}()
	select {
	case <-body.started:
	case <-time.After(5 * time.Second):
		t.Fatal("first CSV import did not start reading")
	}
	rec := postCSV(c, "name,company\nBob,Gamma\n")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("second concurrent CSV import: got %d, want 503; %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Retry-After") != "1" || !strings.Contains(rec.Body.String(), "snapshot_import_busy") {
		t.Fatalf("busy response: retry=%q body=%s", rec.Header().Get("Retry-After"), rec.Body.String())
	}
	close(body.release)
	first := <-done
	if first.Code != http.StatusOK {
		t.Fatalf("first CSV import: %d %s", first.Code, first.Body.String())
	}
	if rec := postCSV(c, "name,company\nCara,Delta\n"); rec.Code != http.StatusOK {
		t.Fatalf("CSV import after the slot was released: %d %s", rec.Code, rec.Body.String())
	}
}
