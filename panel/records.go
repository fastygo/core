package panel

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

// Row is a record as the panel lists it.
type Row struct {
	ID        string         `json:"id"`
	Version   int64          `json:"version"`
	Data      map[string]any `json:"data"`
	CreatedAt time.Time      `json:"createdAt"`
	UpdatedAt time.Time      `json:"updatedAt"`
	DeletedAt *time.Time     `json:"deletedAt,omitempty"`
	DeletedBy string         `json:"deletedBy,omitempty"`
}

func rowOf(r domain.Record) Row {
	return Row{ID: r.ID, Version: r.Version, Data: r.Data, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func (p *Panel) guard(w http.ResponseWriter, r *http.Request, s meta.Session, op string) (schema.Resource, bool) {
	res, err := p.Resource(r.Context(), r.PathValue("dataset"), r.PathValue("collection"))
	if err != nil {
		coreErr(w, err)
		return res, false
	}
	if !p.Can(r.Context(), s.Role, res.Key(), op) {
		writeErr(w, http.StatusForbidden, "forbidden", "Your role may not "+op+" this resource.")
		return res, false
	}
	return res, true
}

func str(v any) string { return strDepth(v, 1) }

func strDepth(v any, depth int) string {
	if depth > maxNestingDepth {
		return ""
	}
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			parts = append(parts, strDepth(e, depth+1))
		}
		return strings.Join(parts, ", ")
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

func num(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	}
	return 0, false
}

func compare(a, b any) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return -1
	}
	if b == nil {
		return 1
	}
	if fa, ok := num(a); ok {
		if fb, ok := num(b); ok {
			switch {
			case fa < fb:
				return -1
			case fa > fb:
				return 1
			}
			return 0
		}
	}
	return strings.Compare(strings.ToLower(str(a)), strings.ToLower(str(b)))
}

func (p *Panel) activity(ctx context.Context, s meta.Session, res schema.Resource, id, action string) {
	_ = p.meta.LogActivity(ctx, meta.Activity{TenantID: activeTenantID(ctx), At: time.Now(), Actor: actor(s), Dataset: res.Dataset, Collection: res.Collection, RecordID: id, Action: action})
	switch action {
	case "created", "updated", "deleted", "restored", "deleted forever":
		url := "/r/" + res.Key()
		if id != "" && action != "deleted" && action != "deleted forever" {
			url += "/" + id
		}
		label := id
		if label == "" {
			label = res.Label
		}
		_ = p.meta.AddNotification(ctx, activeTenantID(ctx), s.Username, res.Singular+" "+action, label, url)
	}
}

func actor(s meta.Session) string {
	if s.Impersonator != "" {
		return s.Impersonator + " as " + s.Username
	}
	return s.Username
}

func (p *Panel) filterActivity(ctx context.Context, s meta.Session, items []meta.Activity) []meta.Activity {
	out := make([]meta.Activity, 0, len(items))
	checkCtx := ctx
	if len(items) > 0 {
		checkCtx = p.TenantContext(ctx)
	}
	for _, a := range items {
		if a.Dataset == "" || a.Collection == "" {
			continue
		}
		if !p.datasetAllowed(ctx, a.Dataset) {
			continue
		}
		if domain.CheckTenantCollection(checkCtx, a.Dataset, a.Collection) != nil {
			continue
		}
		if !p.Can(ctx, s.Role, a.Dataset+"/"+a.Collection, "read") {
			continue
		}
		out = append(out, a)
	}
	return out
}

func (p *Panel) stripPII(ctx context.Context, s meta.Session, res schema.Resource, data map[string]any) map[string]any {
	if data == nil || p.Can(ctx, s.Role, res.Key(), "pii") {
		return data
	}
	hasPII := false
	for _, f := range res.Fields {
		if f.PII {
			hasPII = true
			break
		}
	}
	if !hasPII {
		return data
	}
	clean := make(map[string]any, len(data))
	for k, v := range data {
		clean[k] = v
	}
	for _, f := range res.Fields {
		if f.PII {
			delete(clean, f.Name)
		}
	}
	return clean
}

func (p *Panel) handleActivity(w http.ResponseWriter, r *http.Request, s meta.Session) {
	items, err := p.meta.RecentActivity(r.Context(), activeTenantID(r.Context()), 20)
	if err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"activity": p.filterActivity(r.Context(), s, items)})
}
