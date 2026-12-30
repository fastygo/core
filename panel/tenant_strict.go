package panel

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
)

func (p *Panel) strictTenant(ctx context.Context) bool {
	return p.svc != nil && p.cfg.Tenancy != nil && p.cfg.Tenancy.Column != "" && tenantOf(ctx) != nil
}

// TenantContext attaches the active column-tenant scope to ctx, after registering collections.
// Host plugins and modules that read or write records without going through the service can use
// domain.CheckTenantCollection on this context. Outside column tenancy ctx is returned unchanged.
func (p *Panel) TenantContext(ctx context.Context) context.Context {
	if !p.strictTenant(ctx) {
		return ctx
	}
	p.syncTenantCollections(ctx)
	return p.tenantScopedContext(ctx)
}

func (p *Panel) tenantScopedContext(ctx context.Context) context.Context {
	p.tenantFieldsMu.Lock()
	fields := maps.Clone(p.tenantFieldsDone)
	p.tenantFieldsMu.Unlock()
	return domain.WithTenantScope(ctx, domain.TenantScope{
		ID:                  activeTenantID(ctx),
		Fields:              fields,
		DisableDefaultField: true,
		Strict:              true,
	})
}

// CheckTenantCollection denies a column-tenant caller access to a collection that is registered
// neither as tenant-scoped nor as shared. Call it before any direct access to collection data.
func (p *Panel) CheckTenantCollection(ctx context.Context, dataset, collection string) error {
	if !p.strictTenant(ctx) {
		return domain.CheckTenantCollection(ctx, dataset, collection)
	}
	return domain.CheckTenantCollection(p.TenantContext(ctx), dataset, collection)
}

func (p *Panel) registerMediaTenant(ctx context.Context) error {
	if !p.strictTenant(ctx) {
		return nil
	}
	key := p.mediaDataset() + "/" + mediaCollection
	p.tenantFieldsMu.Lock()
	_, known := p.tenantFieldsDone[key]
	p.tenantFieldsMu.Unlock()
	if !known {
		p.syncTenantCollections(ctx)
	}
	return domain.CheckTenantCollection(p.tenantScopedContext(ctx), p.mediaDataset(), mediaCollection)
}

func rpcServiceError(id any, err error) []byte {
	if !errors.Is(err, domain.ErrTenantUnconfigured) {
		return rpcErrorBody(id, -32000, err.Error())
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{
		"code": -32000, "message": err.Error(), "data": map[string]string{"reason": "tenant_unconfigured"},
	}})
	return append(b, '\n')
}

func (p *Panel) tenantContextOrExisting(ctx context.Context) context.Context {
	if _, ok := domain.TenantScopeFrom(ctx); ok {
		return ctx
	}
	return p.TenantContext(ctx)
}

// strictMCPRequest rejects MCP tool calls on unregistered collections before any tool runs.
// Existing permission checks still answer callers that may not use the tool at all.
func (p *Panel) strictMCPRequest(r *http.Request, s meta.Session, body []byte) ([]byte, bool) {
	ctx := r.Context()
	if !p.strictTenant(ctx) {
		return nil, false
	}
	var call rpcCall
	if json.Unmarshal(body, &call) != nil || call.Method != "tools/call" {
		return nil, false
	}
	args := call.Params.Arguments
	ds, _ := args["datasetId"].(string)
	col, _ := args["collection"].(string)
	if col == "" {
		if input, ok := args["input"].(map[string]any); ok {
			col, _ = input["collection"].(string)
		}
	}
	if ds == "" || col == "" {
		return nil, false
	}
	switch call.Params.Name {
	case "records.list", "records.query":
		if !mcpKeyHasScope(ctx, "records.read") || !p.Can(ctx, s.Role, ds+"/"+col, "read") {
			return nil, false
		}
	case "records.create":
		if !mcpKeyHasScope(ctx, "records.write") || !p.Can(ctx, s.Role, ds+"/"+col, "create") {
			return nil, false
		}
	default:
		if !mcpKeyHasScope(ctx, "modules.call") && !mcpKeyHasScope(ctx, "records.write") {
			return nil, false
		}
	}
	if allowed := p.allowedDatasets(ctx); allowed != nil && !contains(allowed, ds) {
		return nil, false
	}
	if err := p.CheckTenantCollection(ctx, ds, col); err != nil {
		return rpcServiceError(call.ID, err), true
	}
	return nil, false
}
