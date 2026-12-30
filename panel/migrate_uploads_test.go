package panel_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"testing"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

func digestOf(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestMigrateFileUploads(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	m := openMeta(t, ":memory:")
	p := panel.New(svc, m, panel.Config{Dev: true, Media: st})

	good := []byte("legacy file one")
	other := []byte("legacy file two")
	bad := []byte("tampered")
	files := map[string][]byte{digestOf(good): good, digestOf(other): other, digestOf([]byte("original")): bad}
	for _, u := range []meta.UploadMeta{
		{TenantID: "default", Digest: digestOf(good), Name: "one.txt", MIME: "text/plain", UploadedBy: "admin"},
		{TenantID: "acme-eu", Digest: digestOf(good), Name: "one-eu.txt", MIME: "text/plain", UploadedBy: "editor"},
		{TenantID: "default", Digest: digestOf(other), Name: "two.txt", MIME: "text/plain"},
		{TenantID: "default", Digest: digestOf([]byte("missing")), Name: "gone.txt", MIME: "text/plain"},
		{TenantID: "default", Digest: digestOf([]byte("original")), Name: "bad.txt", MIME: "text/plain"},
	} {
		if err := m.PutUploadMeta(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	read := func(_ context.Context, d string) ([]byte, error) {
		b, ok := files[d]
		if !ok {
			return nil, os.ErrNotExist
		}
		return b, nil
	}
	res, err := p.MigrateFileUploads(ctx, read)
	if err != nil {
		t.Fatal(err)
	}
	if res.Rows != 5 || res.Migrated != 3 || len(res.Skipped) != 2 {
		t.Fatalf("migration = %+v, want 5 rows, 3 migrated, 2 skipped", res)
	}
	recs, err := svc.ListRecords(ctx, domain.OfflinePrincipal{}, "panel-media", "media")
	if err != nil || len(recs) != 3 {
		t.Fatalf("media records = %d, %v", len(recs), err)
	}
	if b, err := st.GetBlob(ctx, "sha256:"+digestOf(good)); err != nil || string(b) != string(good) {
		t.Fatalf("blob not stored: %q %v", b, err)
	}
	// Second run changes nothing.
	again, err := p.MigrateFileUploads(ctx, read)
	if err != nil || again.Migrated != 3 {
		t.Fatalf("second migration = %+v, %v", again, err)
	}
	recs, _ = svc.ListRecords(ctx, domain.OfflinePrincipal{}, "panel-media", "media")
	if len(recs) != 3 {
		t.Fatalf("second migration duplicated records: %d", len(recs))
	}
	// Legacy rows stay as a backup.
	all, err := m.AllUploads(ctx)
	if err != nil || len(all) != 5 {
		t.Fatalf("legacy uploads = %d, %v", len(all), err)
	}
}
