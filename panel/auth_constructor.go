package panel

// Temporary auth constructor: edits the per-tenant auth.config.json of
// github.com/fastygo/auth and previews the export tree of its export package.
// Saving a configuration also makes the running panel use it for that tenant
// (see Hooks.ConfigFor in auth_handlers.go).

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/fastygo/auth/config"
	"github.com/fastygo/auth/export"
	authschema "github.com/fastygo/auth/schema"

	"github.com/fastygo/core/meta"
)

// authConfigSchema is schema.JSON from github.com/fastygo/auth.
var authConfigSchema = authschema.JSON

// authConstructorKey is the app_settings key holding the canonical config bytes.
const authConstructorKey = "auth.constructor.config"

func (p *Panel) registerAuthConstructorRoutes(base string) {
	p.api("GET "+base+"/api/auth-constructor", p.handleAuthConstructorGet)
	p.api("POST "+base+"/api/auth-constructor/validate", p.handleAuthConstructorValidate)
	p.api("PUT "+base+"/api/auth-constructor", p.handleAuthConstructorSave)
	p.api("POST "+base+"/api/auth-constructor/export", p.handleAuthConstructorExport)
	p.api("GET "+base+"/api/auth-constructor/export.zip", p.handleAuthConstructorZip)
}

func (p *Panel) requireAuthConstructorAdmin(w http.ResponseWriter, s meta.Session) bool {
	if !hasRole(s.Role, "admin") {
		writeErr(w, http.StatusForbidden, "forbidden", "Only administrators can use the auth constructor.")
		return false
	}
	return true
}

// storedAuthConfig returns the tenant's saved config, or the same AdminitY
// defaults the runtime uses when none is saved.
func (p *Panel) storedAuthConfig(r *http.Request) (config.Config, bool, error) {
	saved, err := p.meta.AppSettings(r.Context(), activeTenantID(r.Context()))
	if err != nil {
		return config.Config{}, false, err
	}
	raw, ok := saved[authConstructorKey]
	if !ok {
		return p.defaultRuntimeAuthConfig(), false, nil
	}
	cfg, err := loadStoredAuthConfig([]byte(raw), authConfigOptions(p.cfg.Dev))
	if err != nil {
		return config.Config{}, false, err
	}
	return cfg, true, nil
}

// readAuthConstructorBody reads an auth configuration document, capped at 1 MiB.
func (p *Panel) readAuthConstructorBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	limit := min(p.maxRequestBytes(), int64(1<<20))
	if bodyState(r) == nil {
		return io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	}
	if err := p.openBody(w, r, p.requestBodyOptions(limit)); err != nil {
		return nil, err
	}
	return io.ReadAll(r.Body)
}

// readAuthConfigBody loads the request body as auth.config.json.
func (p *Panel) readAuthConfigBody(w http.ResponseWriter, r *http.Request) (config.Config, []byte, error) {
	body, err := p.readAuthConstructorBody(w, r)
	if err != nil {
		return config.Config{}, nil, err
	}
	cfg, err := config.LoadWithOptions(body, authConfigOptions(p.cfg.Dev))
	return cfg, body, err
}

func writeAuthConfigError(w http.ResponseWriter, err error) {
	if writeSocialPolicyError(w, err) {
		return
	}
	writeErr(w, http.StatusUnprocessableEntity, "validation", err.Error())
}

func configObject(canonical []byte) json.RawMessage {
	return json.RawMessage(bytes.TrimSpace(canonical))
}

func (p *Panel) handleAuthConstructorGet(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.requireAuthConstructorAdmin(w, s) {
		return
	}
	cfg, stored, err := p.storedAuthConfig(r)
	if err != nil {
		coreErr(w, err)
		return
	}
	canonical, err := config.MarshalWithOptions(cfg, authConfigOptions(p.cfg.Dev))
	if err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config":          configObject(canonical),
		"canonical":       string(canonical),
		"stored":          stored,
		"schema":          json.RawMessage(authConfigSchema),
		"temporary":       true,
		"restartRequired": p.socialRestartRequired(cfg),
	})
}

func (p *Panel) handleAuthConstructorValidate(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.requireAuthConstructorAdmin(w, s) {
		return
	}
	cfg, _, err := p.readAuthConfigBody(w, r)
	if err != nil {
		writeAuthConfigError(w, err)
		return
	}
	canonical, err := config.MarshalWithOptions(cfg, authConfigOptions(p.cfg.Dev))
	if err != nil {
		writeAuthConfigError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "config": configObject(canonical), "canonical": string(canonical), "restartRequired": p.socialRestartRequired(cfg)})
}

func (p *Panel) handleAuthConstructorSave(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.requireAuthConstructorAdmin(w, s) {
		return
	}
	cfg, _, err := p.readAuthConfigBody(w, r)
	if err != nil {
		writeAuthConfigError(w, err)
		return
	}
	if err := p.validateTenantSocialCallbacks(cfg); err != nil {
		writeAuthConfigError(w, err)
		return
	}
	canonical, err := config.MarshalWithOptions(cfg, authConfigOptions(p.cfg.Dev))
	if err != nil {
		writeAuthConfigError(w, err)
		return
	}
	tenant := activeTenantID(r.Context())
	if err := p.meta.PutAppSettings(r.Context(), tenant, map[string]string{authConstructorKey: string(canonical)}); err != nil {
		coreErr(w, err)
		return
	}
	p.forgetTenantAuthConfig(tenant)
	_ = p.meta.LogActivity(r.Context(), meta.Activity{TenantID: tenant, Actor: s.Username, Action: "auth.constructor.save", Collection: "auth-constructor"})
	writeJSON(w, http.StatusOK, map[string]any{"config": configObject(canonical), "canonical": string(canonical), "stored": true, "restartRequired": p.socialRestartRequired(cfg)})
}

// exportAuthConstructor builds the tree exactly as export.BuildWithOptions does.
// For a saved config, the export is byte-identical to fastygo-auth export of
// that config. When the tenant has not saved a config, the panel exports its
// own AdminitY defaults, which differ from the fastygo/auth library defaults.
func exportAuthConstructor(cfg config.Config, dev bool) (export.Tree, []byte, error) {
	tree, err := export.BuildWithOptions(cfg, authConfigOptions(dev))
	if err != nil {
		return nil, nil, err
	}
	canonical, err := config.MarshalWithOptions(cfg, authConfigOptions(dev))
	if err != nil {
		return nil, nil, err
	}
	return tree, canonical, nil
}

func (p *Panel) handleAuthConstructorExport(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.requireAuthConstructorAdmin(w, s) {
		return
	}
	var cfg config.Config
	body, err := p.readAuthConstructorBody(w, r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	if len(bytes.TrimSpace(body)) == 0 {
		cfg, _, err = p.storedAuthConfig(r)
		if err != nil {
			coreErr(w, err)
			return
		}
	} else if cfg, err = config.LoadWithOptions(body, authConfigOptions(p.cfg.Dev)); err != nil {
		writeAuthConfigError(w, err)
		return
	}
	bodyJSON, err := export.ConstructorJSONForWithOptions(cfg, authConfigOptions(p.cfg.Dev))
	if err != nil {
		writeAuthConfigError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(bodyJSON)
}

func (p *Panel) handleAuthConstructorZip(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.requireAuthConstructorAdmin(w, s) {
		return
	}
	cfg, _, err := p.storedAuthConfig(r)
	if err != nil {
		coreErr(w, err)
		return
	}
	tree, _, err := exportAuthConstructor(cfg, p.cfg.Dev)
	if err != nil {
		writeAuthConfigError(w, err)
		return
	}
	archive, err := tree.Zip()
	if err != nil {
		coreErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="auth-export.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(archive)
}
