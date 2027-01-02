package panel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

// MCP serves JSON-RPC 2.0 MCP at POST /mcp through fastygo/server's mcp.Handler.
// This wrapper only applies the panel session, CSRF, role, tenant and PII rules;
// protocol handling and tool dispatch stay in fastygo/server. Module tools, such as
// CRM workflow actions, are registered by their modules through ports.Module.MCPTools.

// MCPPath is the stable MCP endpoint.
const MCPPath = "/mcp"

type mcpSessionKey struct{}

type capture struct {
	header http.Header
	status int
	body   bytes.Buffer
	// underlying is the connection writer, used for read deadlines.
	underlying http.ResponseWriter
}

func (c *capture) Unwrap() http.ResponseWriter { return c.underlying }

func (c *capture) Header() http.Header { return c.header }
func (c *capture) Write(b []byte) (int, error) {
	return c.body.Write(b)
}
func (c *capture) WriteHeader(status int) { c.status = status }

func rpcErrorBody(id any, code int, msg string) []byte {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": msg}})
	return append(b, '\n')
}

// MCPHandler returns the MCP endpoint handler.
func (p *Panel) MCPHandler() http.Handler {
	if err := p.mcpInitError(); err != nil {
		panic(err)
	}
	server := p.mcpServer
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ReadDeadlineProbe != nil {
			ReadDeadlineProbe(w)
		}
		if r.Method != http.MethodPost {
			server.ServeHTTP(w, r)
			return
		}
		var s meta.Session
		var keyScopes []string
		bearer := false
		if r.Header.Get("Authorization") != "" {
			if p.cfg.Tokens == nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write(rpcErrorBody(nil, -32001, "unauthorized"))
				return
			}
			_, rec, err := p.cfg.Tokens.AuthenticateRecord(r)
			if err != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write(rpcErrorBody(nil, -32001, "unauthorized"))
				return
			}
			// Tokens store no roles. Resolve the owner's current role on every request.
			role := "admin"
			username := rec.UserID
			if p.cfg.Users != nil && rec.UserID != "" {
				u, uerr := p.cfg.Users.Find(r.Context(), rec.UserID)
				if uerr != nil {
					writeErr(w, http.StatusForbidden, "forbidden", "Could not resolve the token owner's roles.")
					return
				}
				if u != nil {
					if u.Name != "" {
						username = u.Name
					} else if u.Email != "" {
						username = u.Email
					}
					if u.Role != "" {
						role = u.Role
					}
				}
			}
			assigned, rerr := p.meta.UserRole(r.Context(), username)
			if rerr == nil && assigned != "" {
				role = assigned
			} else if rerr != nil && !errors.Is(rerr, meta.ErrNotFound) {
				// Never fall back to the authentication store's older role on a lookup failure.
				writeErr(w, http.StatusForbidden, "forbidden", "Could not resolve the token owner's roles.")
				return
			}
			s = meta.Session{
				UserID:   rec.UserID,
				Username: username,
				Name:     rec.Name,
				Role:     role,
				Provider: "api_token",
				TenantID: rec.TenantID,
			}
			keyScopes = rec.Scopes
			bearer = true
		} else {
			var ok bool
			s, ok = p.session(r)
			if !ok {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write(rpcErrorBody(nil, -32001, "unauthorized"))
				return
			}
			if r.Header.Get("X-CSRF-Token") != s.CSRF {
				writeErr(w, http.StatusForbidden, "csrf", "Missing or invalid CSRF token.")
				return
			}
		}
		if s.RoleLookupErr != nil {
			writeErr(w, http.StatusForbidden, "forbidden", "Could not resolve the current user role.")
			return
		}
		if !p.Can(r.Context(), s.Role, "plugin:mcp", "read") {
			writeErr(w, http.StatusForbidden, "forbidden", "MCP plugin not allowed.")
			return
		}
		if bearer && s.TenantID != "" {
			// A bearer token is bound to the tenant it was issued for.
			r = InTenant(r, s.TenantID)
		}
		ctx, status, code, msg := p.resolveTenant(r, s)
		if status != 0 {
			writeErr(w, status, code, msg)
			return
		}
		ctx = context.WithValue(ctx, mcpSessionKey{}, s)
		if bearer {
			ctx = context.WithValue(ctx, mcpScopesKey{}, keyScopes)
		}
		r = r.WithContext(ctx)
		// A cookie-session MCP call comes from a browser page, so it must name the tenant
		// that page was rendered for, like every other cookie-session write. A bearer token
		// carries its own tenant and is not switched by another tab.
		if !bearer && !p.expectedTenantMatches(r) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write(rpcErrorBody(nil, -32009, "tenant_changed: "+TenantChangedMessage))
			return
		}
		body, err := p.readMCPBody(w, r)
		if err != nil {
			if !writeBodyFailure(w, err) {
				writeErr(w, http.StatusBadRequest, "bad_request", "Could not read the request.")
			}
			return
		}
		if out, denied := p.strictMCPRequest(r, s, body); denied {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(out)
			return
		}
		body, denied := p.scopeMCPRequest(r, s, body)
		if denied != "" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(rpcErrorBody(nil, -32000, denied))
			return
		}
		body = p.normalizeMCPUniqueEmpty(r.Context(), body)
		if out, handled := p.moduleMCPCall(r, s, body); handled {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(out)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
		rec := &capture{header: http.Header{}, underlying: w}
		if ReadDeadlineProbe != nil {
			ReadDeadlineProbe(rec)
		}
		server.ServeHTTP(rec, r)
		out := p.scopeMCPResponse(r, s, p.mapMCPRecordError(r.Context(), body, rec.body.Bytes()))
		for k, v := range rec.header {
			w.Header()[k] = v
		}
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		w.WriteHeader(rec.status)
		_, _ = w.Write(out)
	})
}

type rpcCall struct {
	ID     any    `json:"id"`
	Method string `json:"method"`
	Params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	} `json:"params"`
}

func (p *Panel) mcpResource(ctx context.Context, args map[string]any) (schema.Resource, bool) {
	ds, _ := args["datasetId"].(string)
	if ds != "" && !mcpAllowedDataset(ctx, ds) {
		return schema.Resource{}, false
	}
	col, _ := args["collection"].(string)
	if ds == "" || col == "" {
		return schema.Resource{}, false
	}
	res, err := p.Resource(ctx, ds, col)
	if err != nil {
		return schema.Resource{}, false
	}
	return res, true
}

// scopeMCPRequest enforces panel RBAC, MCP key scopes and the tenant dataset allowlist on a tools/call request.
func (p *Panel) scopeMCPRequest(r *http.Request, s meta.Session, body []byte) ([]byte, string) {
	var call rpcCall
	if err := json.Unmarshal(body, &call); err != nil || call.Method != "tools/call" {
		return body, ""
	}
	ctx := r.Context()
	name := call.Params.Name
	args := call.Params.Arguments
	if args == nil {
		args = map[string]any{}
	}
	switch name {
	case "records.list", "records.query", "records.create":
		res, ok := p.mcpResource(ctx, args)
		if !ok {
			return body, "forbidden"
		}
		op := "read"
		if name == "records.create" {
			op = "create"
		}
		if !p.Can(ctx, s.Role, res.Key(), op) {
			return body, "forbidden"
		}
		reqScope := "records.read"
		if name == "records.create" {
			reqScope = "records.write"
		}
		if !mcpKeyHasScope(ctx, reqScope) {
			return body, "forbidden"
		}
	default:
		if !mcpKeyHasScope(ctx, "modules.call") && !mcpKeyHasScope(ctx, "records.write") {
			return body, "forbidden"
		}
		// Module tools act on a dataset; the dataset must belong to the active tenant.
		if ds, _ := args["datasetId"].(string); ds != "" {
			if allowed := p.allowedDatasets(ctx); allowed != nil && !contains(allowed, ds) {
				// Same answer as a missing dataset, so another tenant's dataset is not revealed.
				return body, errTenantHidden.Error()
			}
		}
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return body, ""
	}
	params, _ := raw["params"].(map[string]any)
	if params == nil {
		return body, ""
	}
	params["arguments"] = args
	out, err := json.Marshal(raw)
	if err != nil {
		return body, ""
	}
	return out, ""
}

// scopeMCPResponse keeps datasets of the active tenant, drops resources the role cannot read,
// and removes PII fields unless the key has pii.read. Record tenancy is enforced by the store.
func (p *Panel) scopeMCPResponse(r *http.Request, s meta.Session, body []byte) []byte {
	var resp map[string]any
	if err := json.Unmarshal(body, &resp); err != nil {
		return body
	}
	result, ok := resp["result"].(map[string]any)
	if !ok {
		return body
	}
	ctx := r.Context()
	changed := false
	if list, ok := result["datasets"].([]any); ok {
		allowed := p.allowedDatasets(ctx)
		kept := []any{}
		for _, d := range list {
			dm, _ := d.(map[string]any)
			id, _ := dm["id"].(string)
			if allowed == nil || contains(allowed, id) {
				kept = append(kept, d)
			}
		}
		result["datasets"] = kept
		changed = true
	}
	if list, ok := result["records"].([]any); ok {
		kept := []any{}
		for _, item := range list {
			rm, _ := item.(map[string]any)
			ds, _ := rm["datasetId"].(string)
			col, _ := rm["collection"].(string)
			res, err := p.Resource(ctx, ds, col)
			if err != nil || !p.Can(ctx, s.Role, res.Key(), "read") {
				continue
			}
			data, _ := rm["data"].(map[string]any)
			if data != nil {
				data = cleanMarkdown(res, data, false)
				rm["data"] = data
			}
			if !mcpKeyHasScope(ctx, "pii.read") && data != nil {
				for _, f := range res.Fields {
					if f.PII {
						delete(data, f.Name)
					}
				}
			}
			kept = append(kept, item)
		}
		result["records"] = kept
		changed = true
	}
	if !changed {
		return body
	}
	out, err := json.Marshal(resp)
	if err != nil {
		return body
	}
	return append(out, '\n')
}
