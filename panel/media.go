package panel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/ports"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/sanitize"
)

// Media storage (ADR-0002).
//
// Bytes live in fastygo/server's content-addressed ports.MediaStore. Metadata lives in the
// Entity v3 "media" collection of the dataset named by Config.MediaDataset, one record per
// tenant and digest. Core keeps only the digest.

// DefaultMaxUploadBytes is the default upload size limit: 25 MB.
const DefaultMaxUploadBytes int64 = 25 << 20

// DefaultMediaDataset is the dataset that holds media metadata records.
const DefaultMediaDataset = "panel-media"

const mediaCollection = "media"

// blobPrefix is the digest prefix used by fastygo/server's MediaStore.
const blobPrefix = "sha256:"

var mediaModel = []byte(`{
  "$schema": "urn:smarty-cab:entity:3",
  "version": 3,
  "name": "panel-media",
  "collections": [
    {
      "name": "media",
      "fields": [
        {"name": "digest", "type": "string", "required": true},
        {"name": "filename", "type": "string", "required": true},
        {"name": "mime", "type": "string", "required": true},
        {"name": "size", "type": "integer", "required": true},
        {"name": "alt", "type": "string"},
        {"name": "tenant", "type": "string", "required": true},
        {"name": "trashed", "type": "boolean"},
        {"name": "image", "type": "boolean"},
        {"name": "uploadedBy", "type": "string"},
        {"name": "uploadedAt", "type": "string"},
        {"name": "createdAt", "type": "string"},
        {"name": "updatedAt", "type": "string"},
        {"name": "legacyOrder", "type": "integer"}
      ]
    }
  ]
}`)

// BlobDeleter removes an unreferenced blob. By default the panel uses Config.Media when it
// implements DeleteBlob (fastygo/server SQL and memory stores do); otherwise nothing is deleted.
type BlobDeleter interface {
	DeleteBlob(ctx context.Context, digest string) error
}

// unsupportedBlobDeleter is used when Config.Media cannot delete blobs.
type noopBlobDeleter struct{}

func (noopBlobDeleter) DeleteBlob(context.Context, string) error { return nil }

// ErrMediaNotConfigured is returned when Config.Media is nil.
var ErrMediaNotConfigured = errors.New("panel: Config.Media (fastygo/server ports.MediaStore) is required for uploads")

func (p *Panel) maxUploadBytes() int64 {
	if p.cfg.MaxUploadBytes > 0 {
		return p.cfg.MaxUploadBytes
	}
	return DefaultMaxUploadBytes
}

func (p *Panel) mediaDataset() string {
	if p.cfg.MediaDataset != "" {
		return p.cfg.MediaDataset
	}
	return DefaultMediaDataset
}

func mediaRecordID(tenant, digest string) string {
	sum := sha256.Sum256([]byte(tenant + "\x00" + digest))
	return hex.EncodeToString(sum[:])
}

func validDigest(d string) bool {
	return len(d) == 64 && strings.Trim(d, "0123456789abcdef") == ""
}

// ensureMediaDataset creates the media metadata dataset once.
func (p *Panel) ensureMediaDataset(ctx context.Context) error {
	p.mediaMu.Lock()
	defer p.mediaMu.Unlock()
	if p.mediaReady {
		return nil
	}
	admin := domain.OfflinePrincipal{}
	ds, err := p.svc.ListDatasets(ctx, admin)
	if err != nil {
		return err
	}
	found := false
	for _, d := range ds {
		if d.ID == p.mediaDataset() {
			found = true
			upgraded, changed, err := upgradeMediaModel(d.EntityModel)
			if err != nil {
				return err
			}
			if changed {
				if _, err := p.svc.SetDatasetSchema(ctx, admin, d.ID, upgraded); err != nil {
					return err
				}
			}
		}
	}
	if !found {
		if _, err := p.svc.CreateDataset(ctx, admin, domain.Dataset{ID: p.mediaDataset(), Name: p.mediaDataset(), EntityModel: mediaModel}); err != nil {
			return err
		}
	}
	p.mediaReady = true
	return nil
}

func (p *Panel) mediaRecords(ctx context.Context) ([]domain.Record, error) {
	if err := p.ensureMediaDataset(ctx); err != nil {
		return nil, err
	}
	if err := p.registerMediaTenant(ctx); err != nil {
		return nil, err
	}
	return p.svc.ListRecords(ctx, domain.OfflinePrincipal{}, p.mediaDataset(), mediaCollection)
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x == "true" || x == "1"
	case float64:
		return x != 0
	case int64:
		return x != 0
	}
	return false
}

func mediaNum(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case int64:
		return x
	case int:
		return int64(x)
	}
	return 0
}

func mediaItem(rec domain.Record, path string) map[string]any {
	d := rec.Data
	digest := str(d["digest"])
	created := str(d["uploadedAt"])
	if original := str(d["createdAt"]); original != "" {
		created = original
	}
	if created == "" {
		created = rec.CreatedAt.UTC().Format(time.RFC3339)
	}
	updated := str(d["updatedAt"])
	if updated == "" {
		updated = created
	}
	return map[string]any{
		"digest": digest, "name": str(d["filename"]), "mime": str(d["mime"]), "image": truthy(d["image"]),
		"size": mediaNum(d["size"]), "alt": str(d["alt"]), "uploadedBy": str(d["uploadedBy"]), "createdAt": created, "updatedAt": updated,
		"url": path + "/api/uploads/" + digest,
	}
}

func tooLargeMessage(limit int64) string {
	if limit%(1<<20) == 0 {
		return fmt.Sprintf("Files are limited to %d MB.", limit>>20)
	}
	return fmt.Sprintf("Files are limited to %d bytes.", limit)
}

func (p *Panel) handleUpload(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if ReadDeadlineProbe != nil {
		ReadDeadlineProbe(w)
	}
	if !p.Can(r.Context(), s.Role, "media", "create") {
		writeErr(w, http.StatusForbidden, "forbidden", "Role cannot upload files.")
		return
	}
	if p.cfg.Media == nil {
		coreErr(w, ErrMediaNotConfigured)
		return
	}
	limit := p.maxUploadBytes()
	// Leave room for multipart framing, but reject oversized bodies before the file is read.
	bodyLimit := limit + 64<<10
	if r.ContentLength > bodyLimit {
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large", tooLargeMessage(limit))
		return
	}
	if err := p.openBody(w, r, p.requestBodyOptions(bodyLimit)); err != nil {
		if !writeBodyFailure(w, err) {
			writeErr(w, http.StatusBadRequest, "bad_request", "Attach a file.")
		}
		return
	}
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeErr(w, http.StatusRequestEntityTooLarge, "too_large", tooLargeMessage(limit))
			return
		}
		if !writeBodyFailure(w, err) {
			writeErr(w, http.StatusBadRequest, "bad_request", "Attach a file.")
		}
		return
	}
	defer r.MultipartForm.RemoveAll()
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Attach a file.")
		return
	}
	defer f.Close()
	if hdr.Size > limit {
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large", tooLargeMessage(limit))
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Could not read the file.")
		return
	}
	if int64(len(data)) > limit {
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large", tooLargeMessage(limit))
		return
	}
	up, ok := sanitize.CheckUpload(data)
	if !ok {
		writeErr(w, http.StatusUnsupportedMediaType, "unsupported", "This file type is not allowed.")
		return
	}
	if retrySec, code, msg := p.checkUploadQuota(actor(s), int64(len(data))); retrySec > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retrySec))
		writeErr(w, http.StatusTooManyRequests, code, msg)
		return
	}
	ctx := r.Context()
	stored, err := p.cfg.Media.PutBlob(ctx, data)
	if err != nil {
		coreErr(w, err)
		return
	}
	digest := strings.TrimPrefix(stored, blobPrefix)
	tenant := activeTenantID(ctx)
	if err := p.ensureMediaDataset(ctx); err != nil {
		coreErr(w, err)
		return
	}
	if err := p.registerMediaTenant(ctx); err != nil {
		coreErr(w, err)
		return
	}
	name := filepath.Base(hdr.Filename)
	alt := strings.TrimSpace(r.FormValue("alt"))
	now := time.Now().UTC().Format(time.RFC3339Nano)
	fields := map[string]any{
		"digest": digest, "filename": name, "mime": up.MIME, "size": int64(len(data)), "alt": alt,
		"tenant": tenant, "trashed": false, "image": up.Image, "uploadedBy": actor(s),
		"uploadedAt": now, "createdAt": now, "updatedAt": now,
	}
	id := mediaRecordID(tenant, digest)
	admin := domain.OfflinePrincipal{}
	if cur, err := p.svc.GetRecord(ctx, admin, p.mediaDataset(), mediaCollection, id); err == nil {
		if alt == "" {
			fields["alt"] = str(cur.Data["alt"])
		}
		if _, migrated := cur.Data["legacyOrder"]; migrated {
			// Keep the marker so a later migration run does not restore the legacy position.
			fields["legacyOrder"] = int64(-1)
		}
		if _, err := p.svc.PatchRecord(ctx, admin, p.mediaDataset(), mediaCollection, id, fields, cur.Version); err != nil {
			coreErr(w, err)
			return
		}
	} else if _, err := p.svc.CreateRecord(ctx, admin, p.mediaDataset(), mediaCollection, id, fields); err != nil {
		coreErr(w, err)
		return
	}
	p.recordUploadQuota(actor(s), int64(len(data)))
	writeJSON(w, http.StatusCreated, map[string]any{"digest": digest, "mime": up.MIME, "image": up.Image, "name": name, "size": len(data), "url": p.cfg.Path + "/api/uploads/" + digest})
}

// tenantMedia finds the active tenant's media record for digest. Trashed records are skipped unless withTrashed.
func (p *Panel) tenantMedia(ctx context.Context, digest string, withTrashed bool) (domain.Record, bool, error) {
	recs, err := p.mediaRecords(ctx)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.Record{}, false, nil
		}
		return domain.Record{}, false, err
	}
	tenant := activeTenantID(ctx)
	for _, rec := range recs {
		if str(rec.Data["digest"]) == digest && str(rec.Data["tenant"]) == tenant && (withTrashed || !truthy(rec.Data["trashed"])) {
			return rec, true, nil
		}
	}
	return domain.Record{}, false, nil
}

func (p *Panel) handleUploadGet(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.Can(r.Context(), s.Role, "media", "read") {
		writeErr(w, http.StatusForbidden, "forbidden", "Role cannot read files.")
		return
	}
	digest := r.PathValue("digest")
	if !validDigest(digest) || p.cfg.Media == nil {
		writeErr(w, http.StatusNotFound, "not_found", "File not found.")
		return
	}
	_, ok, err := p.tenantMedia(r.Context(), digest, false)
	if err != nil {
		coreErr(w, err)
		return
	}
	if !ok {
		writeErr(w, http.StatusNotFound, "not_found", "File not found.")
		return
	}
	if !p.canAccessMedia(r.Context(), s, digest) {
		writeErr(w, http.StatusForbidden, "forbidden", "You do not have permission to view this file.")
		return
	}
	data, err := p.cfg.Media.GetBlob(r.Context(), blobPrefix+digest)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "File not found.")
		return
	}
	up, ok := sanitize.CheckUpload(data)
	if !ok {
		writeErr(w, http.StatusUnsupportedMediaType, "unsupported", "This file type is not allowed.")
		return
	}
	w.Header().Set("Content-Type", up.MIME)
	w.Header().Set("Content-Disposition", "inline")
	_, _ = w.Write(data)
}

func (p *Panel) handleUploadsList(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.Can(r.Context(), s.Role, "media", "read") {
		writeErr(w, http.StatusForbidden, "forbidden", "Role cannot list files.")
		return
	}
	recs, err := p.mediaRecords(r.Context())
	if err != nil {
		coreErr(w, err)
		return
	}
	tenant := activeTenantID(r.Context())
	type item struct {
		at     time.Time
		legacy int64
		row    map[string]any
	}
	var items []item
	for _, rec := range recs {
		if str(rec.Data["tenant"]) != tenant || truthy(rec.Data["trashed"]) {
			continue
		}
		row := mediaItem(rec, p.cfg.Path)
		at, _ := time.Parse(time.RFC3339Nano, str(row["createdAt"]))
		items = append(items, item{at: at, legacy: mediaNum(rec.Data["legacyOrder"]), row: row})
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if !a.at.Equal(b.at) {
			return a.at.After(b.at)
		}
		if a.legacy > 0 && b.legacy > 0 && a.legacy != b.legacy {
			return a.legacy < b.legacy
		}
		if (a.legacy > 0) != (b.legacy > 0) {
			return a.legacy <= 0
		}
		return str(a.row["digest"]) < str(b.row["digest"])
	})
	if len(items) > 200 {
		items = items[:200]
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, it.row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"uploads": out})
}

// handleUploadDelete moves the tenant's media record to the trash state. The blob stays:
// it is removed only by garbage collection, and only when no media record references it.
func (p *Panel) handleUploadDelete(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.Can(r.Context(), s.Role, "media", "delete") {
		writeErr(w, http.StatusForbidden, "forbidden", "Role cannot delete files.")
		return
	}
	digest := r.PathValue("digest")
	if !validDigest(digest) {
		writeErr(w, http.StatusNotFound, "not_found", "File not found.")
		return
	}
	rec, ok, err := p.tenantMedia(r.Context(), digest, false)
	if err != nil {
		coreErr(w, err)
		return
	}
	if !ok {
		writeErr(w, http.StatusNotFound, "not_found", "File not found.")
		return
	}
	if _, err := p.svc.PatchRecord(r.Context(), domain.OfflinePrincipal{}, p.mediaDataset(), mediaCollection, rec.ID, map[string]any{"trashed": true}, rec.Version); err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// UnreferencedBlobs lists stored blob digests (with the "sha256:" prefix) that no media record
// references. Trashed media records still count as references, so a blob is listed only when
// every record for its digest has been purged.
func (p *Panel) UnreferencedBlobs(ctx context.Context) ([]string, error) {
	if p.cfg.Media == nil {
		return nil, ErrMediaNotConfigured
	}
	blobs, err := p.cfg.Media.ListBlobs(ctx)
	if err != nil {
		return nil, err
	}
	referenced := map[string]bool{}
	// Blobs are deduplicated store-wide, so every tenant's media records count as references,
	// even when the caller context carries a tenant scope.
	if _, scoped := domain.TenantScopeFrom(ctx); scoped {
		ctx = domain.WithTenantScope(ctx, domain.TenantScope{ID: "all-tenants", DisableDefaultField: true})
	}
	recs, err := p.mediaRecords(ctx)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	for _, rec := range recs {
		referenced[blobPrefix+str(rec.Data["digest"])] = true
	}
	var out []string
	for _, b := range blobs {
		if !referenced[b] {
			out = append(out, b)
		}
	}
	sort.Strings(out)
	return out, nil
}

// CollectBlobs deletes unreferenced blobs through the BlobDeleter hook, or through the media
// store's DeleteBlob, and returns the digests it processed.
func (p *Panel) CollectBlobs(ctx context.Context) ([]string, error) {
	unref, err := p.UnreferencedBlobs(ctx)
	if err != nil {
		return nil, err
	}
	d := p.cfg.BlobDeleter
	if d == nil {
		if sd, ok := p.cfg.Media.(BlobDeleter); ok {
			d = sd
		} else {
			d = noopBlobDeleter{}
		}
	}
	for _, digest := range unref {
		if err := d.DeleteBlob(ctx, digest); err != nil {
			return nil, err
		}
	}
	return unref, nil
}

var _ ports.MediaStore

// upgradeMediaModel adds timestamp and ordering fields to a media dataset created by an earlier version.
func upgradeMediaModel(raw json.RawMessage) (json.RawMessage, bool, error) {
	var model map[string]any
	if err := json.Unmarshal(raw, &model); err != nil {
		return nil, false, fmt.Errorf("panel: media schema: %w", err)
	}
	collections, _ := model["collections"].([]any)
	changed := false
	for _, c := range collections {
		col, _ := c.(map[string]any)
		if col["name"] != mediaCollection {
			continue
		}
		fields, _ := col["fields"].([]any)
		have := map[string]bool{}
		for _, f := range fields {
			if m, ok := f.(map[string]any); ok {
				name, _ := m["name"].(string)
				have[name] = true
			}
		}
		for _, add := range [][2]string{{"createdAt", "string"}, {"updatedAt", "string"}, {"legacyOrder", "integer"}} {
			if !have[add[0]] {
				fields = append(fields, map[string]any{"name": add[0], "type": add[1]})
				changed = true
			}
		}
		col["fields"] = fields
	}
	if !changed {
		return raw, false, nil
	}
	out, err := json.Marshal(model)
	return out, true, err
}
