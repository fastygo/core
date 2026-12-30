package panel

import (
	"net/http"
)

func (p *Panel) handleHistory(w http.ResponseWriter, r *http.Request, s Session) {
	res, ok := p.guard(w, r, s, "read")
	if !ok {
		return
	}
	id := r.PathValue("id")
	rec, err := p.svc.GetRecord(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, id)
	if err == nil && !recordInTenant(r.Context(), res, rec.Data) {
		writeErr(w, http.StatusNotFound, "not_found", "Not found.")
		return
	}
	if err := p.CheckTenantCollection(r.Context(), res.Dataset, res.Collection); err != nil {
		coreErr(w, err)
		return
	}
	_ = p.ScrubHistoryPII(r.Context())
	items, err := p.meta.History(r.Context(), activeTenantID(r.Context()), res.Dataset, res.Collection, id, 100)
	if err != nil {
		coreErr(w, err)
		return
	}
	for i := range items {
		items[i].Before = cleanMarkdown(res, p.stripPII(r.Context(), s, res, items[i].Before), false)
		items[i].After = cleanMarkdown(res, p.stripPII(r.Context(), s, res, items[i].After), false)
		if res.TenantField != "" {
			delete(items[i].Before, res.TenantField)
			delete(items[i].After, res.TenantField)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"history": items})
}
