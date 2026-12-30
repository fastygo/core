package panel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
)

// Tenant isolation for module actions is enforced by fastygo/server in the store: the panel
// principal is bound to the active tenant (see bindTenant) and collections are registered with
// SetCollectionTenantField. The panel only keeps the dataset allowlist of the active tenant.

// errTenantHidden is returned as domain.ErrNotFound so callers cannot tell a record or dataset
// in another tenant from a missing one.
var errTenantHidden = fmt.Errorf("%w: record", domain.ErrNotFound)

// CheckModuleTenant reports domain.ErrNotFound when the dataset is outside the active tenant.
// Record-level checks are done by the store.
func (p *Panel) CheckModuleTenant(ctx context.Context, _ meta.Session, dataset string, _ json.RawMessage) error {
	if p.cfg.Tenancy == nil {
		return nil
	}
	if allowed := p.allowedDatasets(ctx); allowed != nil && !contains(allowed, dataset) {
		return errTenantHidden
	}
	return nil
}

// ExecuteModuleAction runs a module action through CoreService.ExecuteAction with the session
// principal, which is bound to the active tenant, after checking the tenant's dataset allowlist.
func (p *Panel) ExecuteModuleAction(ctx context.Context, s meta.Session, dataset, action string, input json.RawMessage) (any, error) {
	if err := p.CheckModuleTenant(ctx, s, dataset, input); err != nil {
		return nil, err
	}
	principal := p.Principal(ctx, s)
	out, err := p.svc.ExecuteAction(p.tenantContextOrExisting(ctx), principal, dataset, action, input)
	if err != nil && p.cfg.Tenancy != nil && errors.Is(err, domain.ErrForbidden) {
		// Do not reveal whether another tenant's dataset exists.
		if allowed := p.allowedDatasets(ctx); allowed != nil && !contains(allowed, dataset) {
			return nil, errTenantHidden
		}
	}
	return out, err
}

// moduleMCPCall handles tools/call for module tools. Protocol responses use the same JSON-RPC
// shape as fastygo/server.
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
		collection, _ := args["collection"].(string)
		if e := p.mcpRecordError(r.Context(), ds, collection, err); e != nil {
			return recordMCPError(call.ID, e), true
		}
		return rpcServiceError(call.ID, err), true
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": call.ID, "result": out})
	return append(b, '\n'), true
}
