package panel_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/panel"
)

var pngBytes = []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 'I', 'H', 'D', 'R'}

type deletingBlobs struct {
	panel.BlobDeleter
	deleted []string
}

func (d *deletingBlobs) DeleteBlob(_ context.Context, digest string) error {
	d.deleted = append(d.deleted, digest)
	return nil
}

func uploadFile(t *testing.T, c *client, name string, data []byte) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", name)
	_, _ = fw.Write(data)
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/admin/api/uploads", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	req.Header.Set("X-CSRF-Token", c.csrf)
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	return rec, nil
}

func TestUploadLimitMediaRecordsAndBlobGC(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	m := openMeta(t, ":memory:")
	del := &deletingBlobs{}
	p := panel.New(svc, m, panel.Config{Dev: true, Media: st, MaxUploadBytes: 1 << 20, BlobDeleter: del})
	if err := p.SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, h: p.Handler()}
	c.login("admin", "admin@123")

	rec, _ := uploadFile(t, c, "a.png", pngBytes)
	if rec.Code != 201 {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	// Same bytes again: deduplicated by digest, one blob.
	if rec, _ := uploadFile(t, c, "again.png", pngBytes); rec.Code != 201 {
		t.Fatalf("second upload: %d", rec.Code)
	}
	blobs, err := st.ListBlobs(ctx)
	if err != nil || len(blobs) != 1 || !strings.HasPrefix(blobs[0], "sha256:") {
		t.Fatalf("blobs = %v, %v", blobs, err)
	}

	// Metadata is an Entity v3 media record, not the meta uploads index.
	recs, err := svc.ListRecords(ctx, domain.OfflinePrincipal{}, "panel-media", "media")
	if err != nil || len(recs) != 1 {
		t.Fatalf("media records = %d, %v", len(recs), err)
	}
	if recs[0].Data["filename"] != "again.png" || recs[0].Data["tenant"] != "default" {
		t.Fatalf("media record data = %v", recs[0].Data)
	}
	if old, _ := m.ListUploads(ctx, "default"); len(old) != 0 {
		t.Fatalf("meta uploads index still used: %v", old)
	}
	// The media dataset is not exposed as a panel resource.
	_, metaOut := c.do("GET", "/admin/api/meta", nil)
	if strings.Contains(toJSON(metaOut), "panel-media") {
		t.Fatalf("media dataset exposed: %v", metaOut)
	}

	// Size limit: a file above the limit is rejected with 413.
	big := append(append([]byte{}, pngBytes...), make([]byte, 1<<20)...)
	if rec, _ := uploadFile(t, c, "big.png", big); rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "1 MB") {
		t.Fatalf("oversized upload: %d %s", rec.Code, rec.Body)
	}

	digest := recs[0].Data["digest"].(string)
	if rec, _ := c.do("DELETE", "/admin/api/uploads/"+digest, nil); rec.Code != 200 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec, _ := c.do("GET", "/admin/api/uploads/"+digest, nil); rec.Code != 404 {
		t.Fatalf("get after delete: %d", rec.Code)
	}
	// Trashed media still references the blob.
	unref, err := p.UnreferencedBlobs(ctx)
	if err != nil || len(unref) != 0 {
		t.Fatalf("trashed media must keep its blob, unreferenced = %v, %v", unref, err)
	}

	// Purge the trashed record: now the blob is unreferenced.
	recs, _ = svc.ListRecords(ctx, domain.OfflinePrincipal{}, "panel-media", "media")
	if _, err := svc.DeleteRecord(ctx, domain.OfflinePrincipal{}, "panel-media", "media", recs[0].ID); err != nil {
		t.Fatal(err)
	}
	unref, err = p.CollectBlobs(ctx)
	if err != nil || len(unref) != 1 || unref[0] != blobs[0] {
		t.Fatalf("unreferenced = %v, %v; want %v", unref, err, blobs)
	}
	if len(del.deleted) != 1 || del.deleted[0] != blobs[0] {
		t.Fatalf("deleter hook calls = %v", del.deleted)
	}
}

func TestDefaultBlobDeleterUsesStore(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	m := openMeta(t, ":memory:")
	p := panel.New(svc, m, panel.Config{Dev: true, Media: st})
	if _, err := st.PutBlob(ctx, []byte("orphan")); err != nil {
		t.Fatal(err)
	}
	got, err := p.CollectBlobs(ctx)
	if err != nil || len(got) != 1 {
		t.Fatalf("collect = %v, %v", got, err)
	}
	if blobs, _ := st.ListBlobs(ctx); len(blobs) != 0 {
		t.Fatalf("store deleter left blobs: %v", blobs)
	}
	// Idempotent: collecting again succeeds.
	if _, err := p.CollectBlobs(ctx); err != nil {
		t.Fatal(err)
	}
}

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
