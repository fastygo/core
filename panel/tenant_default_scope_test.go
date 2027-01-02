package panel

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
	"github.com/fastygo/server/pkg/ports"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/meta"
)

type scopedFixture struct {
	t        *testing.T
	svc      *service.CoreService
	p        *Panel
	h        http.Handler
	cookie   *http.Cookie
	csrf     string
	tenantID string
}

func newScopedFixture(t *testing.T) *scopedFixture {
	t.Helper()
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	model := json.RawMessage(`{"$schema":"urn:smarty-cab:entity:3","version":3,"name":"sales","collections":[
	 {"name":"deals","fields":[{"name":"team_id","type":"string"},{"name":"title","type":"string"}]},
	 {"name":"contacts","fields":[{"name":"name","type":"string"}]},
	 {"name":"notes","fields":[{"name":"body","type":"string"},{"name":"dealId","type":"string"}]},
	 {"name":"brands","fields":[{"name":"name","type":"string"},{"name":"dealId","type":"string"}]},
	 {"name":"events","fields":[{"name":"title","type":"string"}]}]}`)
	admin := domain.OfflinePrincipal{}
	for _, d := range []string{"sales", "other"} {
		if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: d, Name: d, EntityModel: model}); err != nil {
			t.Fatal(err)
		}
	}
	p, h := newInternalTestPanel(t, svc, openMeta(t, ":memory:"), Config{Media: st, Dev: true, Tenancy: &Tenancy{
		Column: "team_id",
		TenantScoped: map[string]bool{
			"contacts":       false,
			"other/contacts": true,
			"brands":         false, // shared even though it references deals
			"notes":          true,
		},
		Of: func(context.Context, meta.Session) []Tenant {
			return []Tenant{{ID: "alpha", Name: "Alpha"}, {ID: "beta", Name: "Beta"}}
		},
	}})
	if err := p.SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}
	f := &scopedFixture{t: t, svc: svc, p: p, h: h, tenantID: "alpha"}
	req := httptest.NewRequest(http.MethodPost, "/admin/api/auth/login", strings.NewReader(`{"username":"admin","password":"admin@123"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	for _, c := range w.Result().Cookies() {
		f.cookie = c
	}
	me := f.do("GET", "/admin/api/auth/me", nil, "")
	var out map[string]any
	_ = json.Unmarshal(me.Body.Bytes(), &out)
	f.csrf, _ = out["csrf"].(string)
	return f
}

func (f *scopedFixture) do(method, path string, body []byte, contentType string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if f.cookie != nil {
		req.AddCookie(f.cookie)
	}
	if f.csrf != "" {
		req.Header.Set("X-CSRF-Token", f.csrf)
	}
	if method != "GET" && method != "HEAD" {
		req.Header.Set("X-Adminity-Tenant", f.tenantID)
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, req)
	return w
}

func (f *scopedFixture) tenant(id string) {
	f.t.Helper()
	if w := f.do("POST", "/admin/api/tenant", []byte(`{"id":"`+id+`"}`), "application/json"); w.Code != 200 {
		f.t.Fatalf("switch tenant: %d %s", w.Code, w.Body)
	}
	f.tenantID = id
}

func scopedCtx(id string) context.Context {
	return context.WithValue(context.Background(), tenantKey{}, &tenantScope{column: "team_id", current: Tenant{ID: id}})
}

func TestColumnTenancyFlagOverridesAndDefaultIsolation(t *testing.T) {
	f := newScopedFixture(t)
	ctx := context.Background()
	admin := domain.OfflinePrincipal{}
	add := func(ds, col, id string, data map[string]any) {
		t.Helper()
		if _, err := f.svc.CreateRecord(ctx, admin, ds, col, id, data); err != nil {
			t.Fatalf("create %s/%s: %v", ds, col, err)
		}
	}
	add("sales", "deals", "d-alpha", map[string]any{"team_id": "alpha", "title": "a"})
	add("sales", "deals", "d-beta", map[string]any{"team_id": "beta", "title": "b"})
	add("sales", "contacts", "c1", map[string]any{"name": "shared contact"})
	add("other", "contacts", "c1", map[string]any{"name": "other contact"})
	add("sales", "brands", "b1", map[string]any{"name": "shared brand", "dealId": "d-beta"})
	add("sales", "notes", "n-beta", map[string]any{"body": "beta note", "dealId": "d-beta"})
	n, err := f.svc.GetRecord(ctx, admin, "sales", "notes", "n-beta")
	if err != nil {
		t.Fatal(err)
	}
	// Logging in already migrated the fixture; assign the owner of this row written afterwards.
	if _, err := f.svc.PatchRecord(ctx, admin, "sales", "notes", n.ID, map[string]any{"team_id": "beta"}, n.Version); err != nil {
		t.Fatal(err)
	}
	add("sales", "events", "e-old", map[string]any{"title": "ownerless old event"})

	for _, tc := range []struct{ key, want string }{
		{"sales/deals", "team_id"},
		{"sales/contacts", ""},
		{"other/contacts", "team_id"},
		{"sales/brands", ""},
		{"sales/notes", "team_id"},
		{"sales/events", "team_id"},
		{"other/events", "team_id"},
	} {
		f.p.Principal(scopedCtx("alpha"), meta.Session{UserID: "admin", Username: "admin", Role: "admin"})
		got, ok := f.p.tenantFieldsDone[tc.key]
		if !ok || got != tc.want {
			t.Errorf("%s registered as %q (registered=%v), want %q", tc.key, got, ok, tc.want)
		}
	}

	list := func(ds, col string) string {
		t.Helper()
		w := f.do("GET", "/admin/api/resources/"+ds+"/"+col+"/records", nil, "")
		if w.Code != 200 {
			t.Fatalf("%s/%s: %d %s", ds, col, w.Code, w.Body)
		}
		return w.Body.String()
	}
	f.tenant("alpha")
	if b := list("sales", "contacts"); !strings.Contains(b, "shared contact") {
		t.Errorf("explicitly shared contacts hidden: %s", b)
	}
	if b := list("other", "contacts"); strings.Contains(b, "other contact") {
		t.Errorf("dataset-specific tenant flag did not override shared flag: %s", b)
	}
	if b := list("sales", "brands"); !strings.Contains(b, "shared brand") {
		t.Errorf("explicit shared flag must override reference inference: %s", b)
	}
	if b := list("sales", "notes"); strings.Contains(b, "beta note") {
		t.Errorf("alpha sees beta note: %s", b)
	}
	if b := list("sales", "events"); strings.Contains(b, "ownerless old event") {
		t.Errorf("ownerless row of unflagged collection visible to tenant: %s", b)
	}
	if _, err := f.svc.GetRecord(ctx, admin, "sales", "events", "e-old"); err != nil {
		t.Errorf("offline principal lost ownerless row: %v", err)
	}

	// A collection added later without any flag is isolated by default.
	pr := f.p.Principal(scopedCtx("beta"), meta.Session{UserID: "admin", Username: "admin", Role: "admin"})
	if _, err := f.svc.CreateRecord(scopedCtx("beta"), pr, "sales", "events", "e-beta", map[string]any{"title": "beta event"}); err != nil {
		t.Fatalf("beta create event: %v", err)
	}
	if b := list("sales", "events"); strings.Contains(b, "beta event") {
		t.Errorf("unflagged collection leaked to alpha: %s", b)
	}

	late := json.RawMessage(`{"$schema":"urn:smarty-cab:entity:3","version":3,"name":"late","collections":[{"name":"fresh","fields":[{"name":"title","type":"string"}]}]}`)
	if _, err := f.svc.CreateDataset(ctx, admin, domain.Dataset{ID: "late", Name: "late", EntityModel: late}); err != nil {
		t.Fatal(err)
	}
	add("late", "fresh", "x", map[string]any{"title": "late ownerless"})
	if b := list("late", "fresh"); strings.Contains(b, "late ownerless") {
		t.Errorf("new unflagged collection is not isolated by default: %s", b)
	}
	if got, ok := f.p.tenantFieldsDone["late/fresh"]; !ok || got != "team_id" {
		t.Errorf("late/fresh registered as %q (registered=%v)", got, ok)
	}

	f.tenant("beta")
	if b := list("sales", "events"); !strings.Contains(b, "beta event") {
		t.Errorf("beta cannot see its own event: %s", b)
	}
	if b := list("sales", "notes"); !strings.Contains(b, "beta note") {
		t.Errorf("beta note hidden from beta: %s", b)
	}
}

func TestMediaPickerRejectsOwnerlessMediaForTenants(t *testing.T) {
	f := newScopedFixture(t)
	ctx := context.Background()
	if err := f.p.ensureMediaDataset(ctx); err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("a", 64)
	owned := strings.Repeat("b", 64)
	for id, d := range map[string]struct{ digest, tenant string }{"legacy": {digest, ""}, "owned": {owned, "alpha"}} {
		st := f.p.cfg.Media.(ports.RecordStore)
		// Write through the store to represent legacy rows whose tenant is empty.
		if _, err := st.CreateRecord(ctx, domain.Record{DatasetID: f.p.mediaDataset(), Collection: mediaCollection, ID: id, Data: map[string]any{
			"digest": d.digest, "filename": id + ".png", "mime": "image/png", "size": int64(1), "tenant": d.tenant,
		}}); err != nil {
			t.Fatalf("create media %s: %v", id, err)
		}
	}
	for _, tenant := range []string{"alpha", "beta"} {
		if f.p.tenantHasMedia(scopedCtx(tenant), digest) {
			t.Errorf("%s can attach media without a tenant", tenant)
		}
	}
	if !f.p.tenantHasMedia(scopedCtx("alpha"), owned) {
		t.Error("alpha cannot attach its own media")
	}
	if f.p.tenantHasMedia(scopedCtx("beta"), owned) {
		t.Error("beta can attach alpha media")
	}
	if !f.p.tenantHasMedia(ctx, digest) {
		t.Error("offline caller cannot attach ownerless media")
	}
	single := New(f.svc, f.p.meta, Config{Media: f.p.cfg.Media, Dev: true})
	if !single.tenantHasMedia(scopedCtx("alpha"), digest) {
		t.Error("panel without tenancy cannot attach ownerless media")
	}
}

func (f *scopedFixture) upload(name string, data []byte) string {
	f.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", name)
	_, _ = fw.Write(data)
	_ = mw.Close()
	w := f.do("POST", "/admin/api/uploads", buf.Bytes(), mw.FormDataContentType())
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	d, _ := out["digest"].(string)
	if d == "" {
		f.t.Fatalf("upload %s: %d %s", name, w.Code, w.Body)
	}
	return d
}

func TestDeduplicatedBlobSurvivesOtherTenantDeletion(t *testing.T) {
	f := newScopedFixture(t)
	ctx := context.Background()
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 'I', 'H', 'D', 'R'}
	private := append(append([]byte{}, png...), 1, 2, 3)

	f.tenant("alpha")
	da := f.upload("a.png", png)
	f.tenant("beta")
	db := f.upload("b.png", png)
	priv := f.upload("private.png", private)
	if da != db {
		t.Fatalf("identical files stored under different digests: %s %s", da, db)
	}

	f.tenant("alpha")
	if w := f.do("GET", "/admin/api/uploads/"+priv, nil, ""); w.Code != http.StatusNotFound {
		t.Fatalf("alpha opened beta file by digest: %d", w.Code)
	}
	if w := f.do("DELETE", "/admin/api/uploads/"+da, nil, ""); w.Code != http.StatusOK {
		t.Fatalf("alpha delete: %d %s", w.Code, w.Body)
	}
	admin := domain.OfflinePrincipal{}
	id := mediaRecordID("alpha", da)
	if _, err := f.svc.DeleteRecord(ctx, admin, f.p.mediaDataset(), mediaCollection, id); err != nil {
		t.Fatalf("purge alpha media: %v", err)
	}

	// Collect as an offline job and inside a tenant context: both must count every tenant's references.
	for _, c := range []context.Context{ctx, scopedCtx("alpha"), domain.WithTenantScope(ctx, domain.TenantScope{ID: "alpha", DisableDefaultField: true, Fields: map[string]string{f.p.mediaDataset() + "/" + mediaCollection: "tenant"}})} {
		if _, err := f.p.CollectBlobs(c); err != nil {
			t.Fatalf("collect blobs: %v", err)
		}
	}

	if w := f.do("GET", "/admin/api/uploads/"+da, nil, ""); w.Code != http.StatusNotFound {
		t.Fatalf("alpha still downloads deleted file: %d", w.Code)
	}
	f.tenant("beta")
	if w := f.do("GET", "/admin/api/uploads/"+db, nil, ""); w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), png) {
		t.Fatalf("beta download after alpha deletion: %d %q", w.Code, w.Body.Bytes())
	}

	// Once beta also purges the file, the blob is collected.
	if _, err := f.svc.DeleteRecord(ctx, admin, f.p.mediaDataset(), mediaCollection, mediaRecordID("beta", db)); err != nil {
		t.Fatalf("purge beta media: %v", err)
	}
	got, err := f.p.CollectBlobs(ctx)
	if err != nil || len(got) != 1 || got[0] != blobPrefix+db {
		t.Fatalf("collect after last reference = %v, %v", got, err)
	}
}
