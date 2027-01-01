package panel

// Temporary auth constructor: edits the per-tenant auth.config.json of
// github.com/fastygo/auth and previews the export tree of its export package.
// The constructor only stores and exports configuration; it does not change
// how the running panel authenticates.

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/fastygo/auth/config"
	"github.com/fastygo/auth/export"

	"github.com/fastygo/core/meta"
)

// authConfigSchema is a verbatim copy of schema/auth.config.schema.json from
// github.com/fastygo/auth. TestAuthConstructorSchemaMatchesModule checks it.
//
//go:embed authschema/auth.config.schema.json
var authConfigSchema []byte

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

// storedAuthConfig returns the tenant's saved config, or the defaults when none is saved.
func (p *Panel) storedAuthConfig(r *http.Request) (config.Config, bool, error) {
	saved, err := p.meta.AppSettings(r.Context(), activeTenantID(r.Context()))
	if err != nil {
		return config.Config{}, false, err
	}
	raw, ok := saved[authConstructorKey]
	if !ok {
		return config.Defaults(), false, nil
	}
	cfg, err := config.Load([]byte(raw))
	if err != nil {
		return config.Config{}, false, err
	}
	return cfg, true, nil
}

// readAuthConfigBody loads the request body as auth.config.json.
func readAuthConfigBody(w http.ResponseWriter, r *http.Request) (config.Config, []byte, error) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		return config.Config{}, nil, err
	}
	cfg, err := config.Load(body)
	return cfg, body, err
}

func writeAuthConfigError(w http.ResponseWriter, err error) {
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
	canonical, err := config.Marshal(cfg)
	if err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config":    configObject(canonical),
		"canonical": string(canonical),
		"stored":    stored,
		"schema":    json.RawMessage(authConfigSchema),
		"temporary": true,
	})
}

func (p *Panel) handleAuthConstructorValidate(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.requireAuthConstructorAdmin(w, s) {
		return
	}
	cfg, _, err := readAuthConfigBody(w, r)
	if err != nil {
		writeAuthConfigError(w, err)
		return
	}
	canonical, err := config.Marshal(cfg)
	if err != nil {
		writeAuthConfigError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "config": configObject(canonical), "canonical": string(canonical)})
}

func (p *Panel) handleAuthConstructorSave(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.requireAuthConstructorAdmin(w, s) {
		return
	}
	cfg, _, err := readAuthConfigBody(w, r)
	if err != nil {
		writeAuthConfigError(w, err)
		return
	}
	canonical, err := config.Marshal(cfg)
	if err != nil {
		writeAuthConfigError(w, err)
		return
	}
	tenant := activeTenantID(r.Context())
	if err := p.meta.PutAppSettings(r.Context(), tenant, map[string]string{authConstructorKey: string(canonical)}); err != nil {
		coreErr(w, err)
		return
	}
	_ = p.meta.LogActivity(r.Context(), meta.Activity{TenantID: tenant, Actor: s.Username, Action: "auth.constructor.save", Collection: "auth-constructor"})
	writeJSON(w, http.StatusOK, map[string]any{"config": configObject(canonical), "canonical": string(canonical), "stored": true})
}

// exportAuthConstructor builds the tree exactly as export.Build does.
func exportAuthConstructor(cfg config.Config) (export.Tree, []byte, error) {
	tree, err := export.Build(cfg)
	if err != nil {
		return nil, nil, err
	}
	canonical, err := config.Marshal(cfg)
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
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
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
	} else if cfg, err = config.Load(body); err != nil {
		writeAuthConfigError(w, err)
		return
	}
	tree, canonical, err := exportAuthConstructor(cfg)
	if err != nil {
		writeAuthConfigError(w, err)
		return
	}
	treeJSON, err := json.Marshal(tree)
	if err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"tree":      json.RawMessage(treeJSON),
		"paths":     tree.Paths(),
		"manifest":  json.RawMessage(tree[export.ManifestName]),
		"canonical": string(canonical),
	})
}

// authConstructorZip writes the tree as a zip with sorted entries and a fixed
// timestamp, so the same config always yields the same archive bytes.
func authConstructorZip(tree export.Tree) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, p := range tree.Paths() {
		h := &zip.FileHeader{Name: p, Method: zip.Deflate, Modified: time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)}
		fw, err := zw.CreateHeader(h)
		if err != nil {
			return nil, err
		}
		if _, err := fw.Write(tree[p]); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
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
	tree, _, err := exportAuthConstructor(cfg)
	if err != nil {
		writeAuthConfigError(w, err)
		return
	}
	archive, err := authConstructorZip(tree)
	if err != nil {
		coreErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="auth-export.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(archive)
}
