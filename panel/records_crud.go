package panel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/sanitize"
	"github.com/fastygo/core/schema"
)

// normalize cleans and checks input against the resource schema. The core validates types again.
func normalize(res schema.Resource, in map[string]any, partial bool) (map[string]any, map[string]string) {
	out := map[string]any{}
	errs := map[string]string{}
	for _, f := range res.Fields {
		v, present := in[f.Name]
		if f.Readonly {
			if present && f.Name != res.TenantField {
				errs[f.Name] = "readonly"
			}
			continue
		}
		if !present {
			if !partial && f.Required {
				errs[f.Name] = "required"
			}
			continue
		}
		if s, ok := v.(string); ok {
			v = strings.TrimSpace(s)
			if isMarkdownField(f) {
				v = strings.TrimSpace(sanitize.MarkdownSource(v.(string)))
			} else if f.Type == "text" && looksLikeHTML(s) {
				v = sanitize.HTML(s)
			}
		} else if isMarkdownField(f) {
			v = cleanMarkdownValue(v)
		}
		if res.Strict && normalizeStrictEmpty(f, v, partial, out, errs) {
			continue
		}
		empty := v == nil || v == "" || (isEmptyList(v))
		if empty {
			if f.Required {
				errs[f.Name] = "required"
				continue
			}
			if partial || (v == nil && len(f.AttributeSets) > 0) {
				out[f.Name] = nil
			}
			continue
		}
		switch f.Type {
		case "integer", "money":
			if s, ok := v.(string); ok {
				n, err := strconv.ParseInt(s, 10, 64)
				if err != nil {
					errs[f.Name] = "integer"
					continue
				}
				v = n
			}
		case "number", "decimal":
			if f.Type == "decimal" {
				// The server stores decimal fields as exact strings.
			} else if s, ok := v.(string); ok {
				n, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
				if err != nil {
					errs[f.Name] = "number"
					continue
				}
				v = n
			}
		case "boolean":
			if s, ok := v.(string); ok {
				v = s == "true" || s == "1" || s == "on"
			}
		case "email":
			if s, ok := v.(string); !ok || !strings.Contains(s, "@") {
				errs[f.Name] = "email"
				continue
			}
		case "json":
			if s, ok := v.(string); ok {
				var parsed any
				if err := json.Unmarshal([]byte(s), &parsed); err != nil {
					errs[f.Name] = "json"
					continue
				}
				v = parsed
			}
		case "enum":
			if len(f.Options) > 0 && !contains(f.Options, str(v)) {
				errs[f.Name] = "option"
				continue
			}
		}
		out[f.Name] = v
	}
	return out, errs
}

func isEmptyList(v any) bool {
	l, ok := v.([]any)
	return ok && len(l) == 0
}

func looksLikeHTML(s string) bool {
	return strings.Contains(s, "<") && strings.Contains(s, ">")
}

func writeFieldErrs(w http.ResponseWriter, errs map[string]string) {
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]any{"code": "validation", "message": "Check the highlighted fields.", "fields": errs}})
}

func (p *Panel) handleCreate(w http.ResponseWriter, r *http.Request, s meta.Session) {
	res, ok := p.guard(w, r, s, "create")
	if !ok {
		return
	}
	var body struct {
		ID   string         `json:"id"`
		Data map[string]any `json:"data"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	data, errs := normalize(res, body.Data, false)
	if len(errs) > 0 {
		writeFieldErrs(w, errs)
		return
	}
	if errs := p.checkMediaFields(r.Context(), res, data); len(errs) > 0 {
		writeFieldErrs(w, errs)
		return
	}
	for k, v := range data {
		if v == nil && !preservesNullAttributes(res, k, body.Data) && !(res.Strict && strictNullable(res, k)) {
			delete(data, k)
		}
	}
	if errs := p.checkTreeParent(r.Context(), s, res, body.ID, data); len(errs) > 0 {
		writeFieldErrs(w, errs)
		return
	}
	data = p.uniqueData(r.Context(), res.Dataset, res.Collection, data, false)
	stampTenant(r.Context(), res, data)
	rec, err := p.svc.CreateRecord(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, body.ID, data)
	if err != nil {
		p.recordErr(w, r, res.Dataset, res.Collection, err)
		return
	}
	p.activity(r.Context(), s, res, rec.ID, "created")
	p.addHistory(r.Context(), res, actor(s), rec.ID, "created", nil, rec.Data)
	writeJSON(w, http.StatusCreated, markdownRow(res, rowOf(rec)))
}

func (p *Panel) handleGet(w http.ResponseWriter, r *http.Request, s meta.Session) {
	res, ok := p.guard(w, r, s, "read")
	if !ok {
		return
	}
	id := r.PathValue("id")
	rec, err := p.svc.GetRecord(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, id)
	if err != nil {
		coreErr(w, err)
		return
	}
	if !recordInTenant(r.Context(), res, rec.Data) {
		writeErr(w, http.StatusNotFound, "not_found", "Not found.")
		return
	}
	row := rowOf(rec)
	if !p.canRecord(r.Context(), s, res, "read", row) {
		writeErr(w, http.StatusForbidden, "forbidden", "You do not have permission to view this record.")
		return
	}
	row.Data = p.stripPII(r.Context(), s, res, row.Data)
	rows := []Row{row}
	p.resolveRelations(r.Context(), s, res, rows)
	res = temporalResource(res, rows)
	related := []map[string]any{}
	all, _ := p.resources(r.Context())
	for _, other := range all {
		if other.Dataset != res.Dataset || !p.Can(r.Context(), s.Role, other.Key(), "read") {
			continue
		}
		for _, f := range other.Fields {
			if f.Target != res.Collection || (f.Control != "belongsTo" && f.Control != "manyToMany") {
				continue
			}
			var recs []domain.Record
			var err error
			if f.Control == "belongsTo" {
				// Equality on a scalar reference is filtered by the store.
				var page domain.Page
				page, err = p.svc.ListRecordsQuery(r.Context(), p.Principal(r.Context(), s), other.Dataset, other.Collection, domain.ListQuery{Filters: []domain.Eq{{Field: f.Name, Value: id}}})
				recs = page.Records
			} else {
				recs, err = p.svc.ListRecords(r.Context(), p.Principal(r.Context(), s), other.Dataset, other.Collection)
			}
			if err != nil {
				continue
			}
			items := []Row{}
			for _, x := range recs {
				if !recordInTenant(r.Context(), other, x.Data) {
					continue
				}
				v := x.Data[f.Name]
				hit := str(v) == id
				if list, ok := v.([]any); ok {
					for _, e := range list {
						hit = hit || str(e) == id
					}
				}
				if hit {
					xr := rowOf(x)
					xr.Data = p.stripPII(r.Context(), s, other, xr.Data)
					items = append(items, xr)
				}
			}
			if len(items) > 50 {
				items = items[:50]
			}
			p.resolveRelations(r.Context(), s, other, items)
			other = temporalResource(other, items)
			items = cleanMarkdownRows(other, items, true)
			related = append(related, map[string]any{"resource": other, "field": f.Name, "records": items, "total": len(items)})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"resource": res, "record": markdownRow(res, rows[0]), "related": related})
}

func (p *Panel) handlePatch(w http.ResponseWriter, r *http.Request, s meta.Session) {
	res, ok := p.guard(w, r, s, "update")
	if !ok {
		return
	}
	var body struct {
		Version int64          `json:"version"`
		Data    map[string]any `json:"data"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	data, errs := normalize(res, body.Data, true)
	if len(errs) > 0 {
		writeFieldErrs(w, errs)
		return
	}
	if errs := p.checkMediaFields(r.Context(), res, data); len(errs) > 0 {
		writeFieldErrs(w, errs)
		return
	}
	if errs := p.checkTreeParent(r.Context(), s, res, r.PathValue("id"), data); len(errs) > 0 {
		writeFieldErrs(w, errs)
		return
	}
	if res.TenantField != "" {
		delete(data, res.TenantField)
		cur, err := p.svc.GetRecord(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, r.PathValue("id"))
		if err != nil {
			coreErr(w, err)
			return
		}
		if !recordInTenant(r.Context(), res, cur.Data) {
			writeErr(w, http.StatusNotFound, "not_found", "Not found.")
			return
		}
	}
	var beforePatch map[string]any
	if prev, err := p.svc.GetRecord(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, r.PathValue("id")); err == nil {
		if !p.canRecord(r.Context(), s, res, "update", rowOf(prev)) {
			writeErr(w, http.StatusForbidden, "forbidden", "You do not have permission to update this record.")
			return
		}
		beforePatch = prev.Data
	}
	data = p.uniqueData(r.Context(), res.Dataset, res.Collection, data, true)
	rec, err := p.svc.PatchRecord(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, r.PathValue("id"), data, body.Version)
	if err != nil {
		p.recordErr(w, r, res.Dataset, res.Collection, err)
		return
	}
	p.activity(r.Context(), s, res, rec.ID, "updated")
	p.addHistory(r.Context(), res, actor(s), rec.ID, "updated", beforePatch, rec.Data)
	writeJSON(w, http.StatusOK, markdownRow(res, rowOf(rec)))
}

// softDelete copies the record into the trash, then deletes it from the core.
// The two stores cannot share a transaction, so a failed core deletion is compensated
// by restoring the previous trash state. A record is never removed before its copy is saved.
func (p *Panel) softDelete(ctx context.Context, s meta.Session, res schema.Resource, id string) error {
	p.trashMu.Lock()
	defer p.trashMu.Unlock()
	rec, err := p.svc.GetRecord(ctx, p.Principal(ctx, s), res.Dataset, res.Collection, id)
	if err != nil {
		return err
	}
	if !recordInTenant(ctx, res, rec.Data) {
		return domain.ErrNotFound
	}
	if !p.canRecord(ctx, s, res, "delete", rowOf(rec)) {
		return domain.ErrForbidden
	}
	item := meta.TrashItem{TenantID: activeTenantID(ctx), Dataset: res.Dataset, Collection: res.Collection, ID: id, Data: rec.Data, Version: rec.Version, CreatedAt: rec.CreatedAt.Format(time.RFC3339), DeletedAt: time.Now(), DeletedBy: actor(s)}
	previous, err := p.meta.StageTrash(ctx, item)
	if err != nil {
		return fmt.Errorf("save record to trash: %w", err)
	}
	if _, err := p.svc.DeleteRecord(ctx, p.Principal(ctx, s), res.Dataset, res.Collection, id); err != nil {
		// The request may have been canceled; compensation must still run.
		cleanup := context.WithoutCancel(ctx)
		// Keep the trash copy unless the core record is confirmed to still exist.
		if _, checkErr := p.svc.GetRecord(cleanup, domain.OfflinePrincipal{}, res.Dataset, res.Collection, id); checkErr != nil {
			p.log.Error("trash: core deletion failed; keeping trash copy", "dataset", res.Dataset, "collection", res.Collection, "id", id, "error", err, "check", checkErr)
			return fmt.Errorf("delete record: %w", errors.Join(err, checkErr))
		}
		var rollbackErr error
		if previous != nil {
			rollbackErr = p.meta.PutTrash(cleanup, *previous)
		} else {
			rollbackErr = p.meta.DropTrash(cleanup, item.TenantID, res.Dataset, res.Collection, id)
		}
		if rollbackErr != nil {
			p.log.Error("trash: rollback failed", "dataset", res.Dataset, "collection", res.Collection, "id", id, "error", rollbackErr)
			return fmt.Errorf("delete record: %w", errors.Join(err, fmt.Errorf("roll back trash: %w", rollbackErr)))
		}
		return err
	}
	p.activity(ctx, s, res, id, "deleted")
	_ = p.meta.AddHistory(ctx, activeTenantID(ctx), actor(s), res.Dataset, res.Collection, id, "deleted", nil, nil)
	return nil
}

func (p *Panel) restore(ctx context.Context, s meta.Session, res schema.Resource, id string) error {
	if err := p.CheckTenantCollection(ctx, res.Dataset, res.Collection); err != nil {
		return err
	}
	p.trashMu.Lock()
	defer p.trashMu.Unlock()
	tid := activeTenantID(ctx)
	t, err := p.meta.TrashItem(ctx, tid, res.Dataset, res.Collection, id)
	if err != nil {
		return fmt.Errorf("%w: not in trash", domain.ErrNotFound)
	}
	if !p.canRecord(ctx, s, res, "restore", Row{ID: t.ID, Version: t.Version, Data: t.Data}) {
		return domain.ErrForbidden
	}
	if _, err := p.svc.CreateRecord(ctx, p.Principal(ctx, s), res.Dataset, res.Collection, id, p.uniqueData(ctx, res.Dataset, res.Collection, t.Data, false)); err != nil {
		return err
	}
	if err := p.meta.DropTrash(ctx, tid, res.Dataset, res.Collection, id); err != nil {
		return err
	}
	p.activity(ctx, s, res, id, "restored")
	return nil
}

func (p *Panel) forceDelete(ctx context.Context, res schema.Resource, id string) error {
	if err := p.CheckTenantCollection(ctx, res.Dataset, res.Collection); err != nil {
		return err
	}
	p.trashMu.Lock()
	defer p.trashMu.Unlock()
	if err := p.runErasureHooks(ctx, res, id); err != nil {
		return err
	}
	tid := activeTenantID(ctx)
	if err := p.meta.DropTrash(ctx, tid, res.Dataset, res.Collection, id); err != nil {
		return err
	}
	if err := p.meta.PutErasureTombstone(ctx, tid, res.Dataset, res.Collection, id); err != nil {
		return err
	}
	return p.meta.DeleteHistoryForRecord(ctx, tid, res.Dataset, res.Collection, id)
}

// RecordErasure writes an erasure tombstone and removes history for a permanently erased or anonymized record.
func (p *Panel) RecordErasure(ctx context.Context, dataset, collection, id string) error {
	tid := activeTenantID(ctx)
	if err := p.meta.PutErasureTombstone(ctx, tid, dataset, collection, id); err != nil {
		return err
	}
	return p.meta.DeleteHistoryForRecord(ctx, tid, dataset, collection, id)
}

func (p *Panel) handleDelete(w http.ResponseWriter, r *http.Request, s meta.Session) {
	force := r.URL.Query().Get("force") == "1"
	op := "delete"
	if force {
		op = "forceDelete"
	}
	res, ok := p.guard(w, r, s, op)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if force {
		if err := p.forceDelete(r.Context(), res, id); err != nil {
			coreErr(w, err)
			return
		}
		p.activity(r.Context(), s, res, id, "deleted forever")
	} else if err := p.softDelete(r.Context(), s, res, id); err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (p *Panel) handleBulk(w http.ResponseWriter, r *http.Request, s meta.Session) {
	var body struct {
		Action string         `json:"action"`
		IDs    []string       `json:"ids"`
		Data   map[string]any `json:"data"`
	}
	if err := decode(r, &body); err != nil || len(body.IDs) == 0 || len(body.IDs) > 500 {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	op := map[string]string{"delete": "delete", "restore": "restore", "forceDelete": "forceDelete", "update": "update"}[body.Action]
	if op == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "Unknown action.")
		return
	}
	res, ok := p.guard(w, r, s, op)
	if !ok {
		return
	}
	if (body.Action == "delete" || body.Action == "forceDelete") && !p.RequireConfirmation(w, r, s) {
		return
	}
	done := 0
	failed := map[string]string{}
	var patch map[string]any
	if body.Action == "update" {
		var errs map[string]string
		patch, errs = normalize(res, body.Data, true)
		if len(errs) == 0 {
			patch = p.uniqueData(r.Context(), res.Dataset, res.Collection, patch, true)
		}
		if len(errs) > 0 {
			writeFieldErrs(w, errs)
			return
		}
		if errs := p.checkMediaFields(r.Context(), res, patch); len(errs) > 0 {
			writeFieldErrs(w, errs)
			return
		}
	}
	for _, id := range body.IDs {
		var err error
		switch body.Action {
		case "delete":
			err = p.softDelete(r.Context(), s, res, id)
		case "restore":
			err = p.restore(r.Context(), s, res, id)
		case "forceDelete":
			err = p.forceDelete(r.Context(), res, id)
			if err == nil {
				p.activity(r.Context(), s, res, id, "deleted forever")
			}
		case "update":
			if res.TenantField != "" {
				delete(patch, res.TenantField)
			}
			var cur domain.Record
			cur, err = p.svc.GetRecord(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, id)
			if err != nil {
				failed[id] = err.Error()
				continue
			}
			if !recordInTenant(r.Context(), res, cur.Data) {
				failed[id] = domain.ErrNotFound.Error()
				continue
			}
			_, err = p.svc.PatchRecord(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, id, patch, cur.Version)
			if err == nil {
				p.activity(r.Context(), s, res, id, "updated")
			}
		}
		if err != nil {
			failed[id] = p.recordErrorText(r.Context(), res.Dataset, res.Collection, err)
			continue
		}
		done++
	}
	writeJSON(w, http.StatusOK, map[string]any{"done": done, "failed": failed})
}

// preservesNullAttributes keeps an explicitly null attributes object distinct from an absent one.
func preservesNullAttributes(res schema.Resource, key string, raw map[string]any) bool {
	v, present := raw[key]
	if !present {
		return false
	}
	for _, f := range res.Fields {
		if f.Name == key && len(f.AttributeSets) > 0 {
			if v == nil {
				return true
			}
			if s, ok := v.(string); ok && strings.TrimSpace(s) == "null" {
				return true
			}
		}
	}
	return false
}
