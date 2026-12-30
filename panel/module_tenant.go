package panel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
)

// Interim tenant isolation for module actions (temporary until fastygo/server enforces
// tenant isolation in the store). The record check runs inside the same store transaction
// as the action, because nested CoreService.Atomic calls join the outer transaction.

// ErrTenantHidden is returned as domain.ErrNotFound so callers cannot tell a record in
// another tenant from a missing record.
var errTenantHidden = fmt.Errorf("%w: record", domain.ErrNotFound)

// moduleRecordIDs extracts record identifiers from a module action input.
func moduleRecordIDs(input json.RawMessage) []string {
	var m map[string]any
	if json.Unmarshal(input, &m) != nil {
		return nil
	}
	var ids []string
	for k, raw := range m {
		if k != "id" && !strings.HasSuffix(k, "Id") && !strings.HasSuffix(k, "ID") {
			continue
		}
		if k == "datasetId" || k == "datasetID" {
			continue
		}
		switch v := raw.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				ids = append(ids, strings.TrimSpace(v))
			}
		case []any:
			for _, item := range v {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					ids = append(ids, strings.TrimSpace(s))
				}
			}
		}
	}
	return ids
}

// CheckModuleTenant reports domain.ErrNotFound when the dataset is outside the active tenant,
// or when a record named in the input exists in the dataset but belongs to another tenant.
// Call it inside the transaction that runs the action.
func (p *Panel) CheckModuleTenant(ctx context.Context, s meta.Session, dataset string, input json.RawMessage) error {
	if p.cfg.Tenancy == nil {
		return nil
	}
	if allowed := p.allowedDatasets(ctx); allowed != nil && !contains(allowed, dataset) {
		return errTenantHidden
	}
	col := ""
	if sc := tenantOf(ctx); sc != nil {
		col = sc.column
	}
	if col == "" {
		return nil
	}
	ids := moduleRecordIDs(input)
	if len(ids) == 0 {
		return nil
	}
	rs, err := p.resources(ctx)
	if err != nil {
		return err
	}
	principal := p.Principal(ctx, s)
	for _, id := range ids {
		for _, res := range rs {
			if res.Dataset != dataset {
				continue
			}
			rec, err := p.svc.GetRecord(ctx, principal, dataset, res.Collection, id)
			if err != nil {
				continue
			}
			if str(rec.Data[col]) != activeTenantID(ctx) {
				return errTenantHidden
			}
		}
	}
	return nil
}

// ExecuteModuleAction runs a module action through CoreService.ExecuteAction after checking,
// in the same transaction, that the dataset and referenced records belong to the active tenant.
// Results are filtered to the active tenant when column tenancy is active.
func (p *Panel) ExecuteModuleAction(ctx context.Context, s meta.Session, dataset, action string, input json.RawMessage) (any, error) {
	var out any
	err := p.svc.Atomic(ctx, func(txCtx context.Context) error {
		if err := p.CheckModuleTenant(txCtx, s, dataset, input); err != nil {
			return err
		}
		res, err := p.svc.ExecuteAction(txCtx, p.Principal(txCtx, s), dataset, action, input)
		if err != nil {
			return err
		}
		out = p.scopeModuleResult(txCtx, res)
		return nil
	})
	if err != nil && p.cfg.Tenancy != nil && errors.Is(err, domain.ErrForbidden) {
		// Do not reveal whether another tenant's dataset exists.
		if allowed := p.allowedDatasets(ctx); allowed != nil && !contains(allowed, dataset) {
			return nil, errTenantHidden
		}
	}
	return out, err
}

// scopeModuleResult drops records of other tenants from module action results.
func (p *Panel) scopeModuleResult(ctx context.Context, out any) any {
	sc := tenantOf(ctx)
	if sc == nil || sc.column == "" || out == nil {
		return out
	}
	b, err := json.Marshal(out)
	if err != nil {
		return out
	}
	var v any
	if json.Unmarshal(b, &v) != nil {
		return out
	}
	return filterTenantValue(ctx, sc.column, v)
}

func filterTenantValue(ctx context.Context, col string, v any) any {
	switch x := v.(type) {
	case []any:
		out := make([]any, 0, len(x))
		for _, item := range x {
			if m, ok := item.(map[string]any); ok {
				if data, ok := m["data"].(map[string]any); ok {
					if tv, has := data[col]; has && str(tv) != activeTenantID(ctx) {
						continue
					}
				}
			}
			out = append(out, filterTenantValue(ctx, col, item))
		}
		return out
	case map[string]any:
		for k, item := range x {
			x[k] = filterTenantValue(ctx, col, item)
		}
		if n, ok := x["staleCount"]; ok {
			if recs, ok := x["records"].([]any); ok {
				_ = n
				x["staleCount"] = len(recs)
			}
		}
		return x
	}
	return v
}

// moduleMCPCall handles tools/call for module tools so the tenant check and the action
// share one transaction. Protocol responses use the same JSON-RPC shape as fastygo/server.
func (p *Panel) moduleMCPCall(r *http.Request, s meta.Session, body []byte) ([]byte, bool) {
	var call rpcCall
	if json.Unmarshal(body, &call) != nil || call.Method != "tools/call" {
		return nil, false
	}
	action := ""
	var required domain.Capability
	for _, mt := range p.svc.ModuleMCPTools() {
		if mt.Name == call.Params.Name {
			action = mt.Action
			if action == "" {
				action = mt.Name
			}
			required = mt.RequiredCap
			break
		}
	}
	if action == "" {
		return nil, false
	}
	args := call.Params.Arguments
	ds, _ := args["datasetId"].(string)
	input, _ := json.Marshal(args["input"])
	if args["input"] == nil {
		input = []byte("{}")
	}
	principal := p.Principal(r.Context(), s)
	if required != "" && !domain.CanOn(principal, ds, required) {
		return rpcErrorBody(call.ID, -32000, domain.ErrForbidden.Error()), true
	}
	out, err := p.ExecuteModuleAction(r.Context(), s, ds, action, input)
	if err != nil {
		return rpcErrorBody(call.ID, -32000, err.Error()), true
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": call.ID, "result": out})
	return append(b, '\n'), true
}
