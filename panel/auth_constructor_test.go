package panel_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	authschema "github.com/fastygo/auth/schema"

	"github.com/fastygo/auth/config"
	"github.com/fastygo/auth/export"
)

func exampleConfig(t *testing.T, name string) []byte {
	t.Helper()
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/fastygo/auth").Output()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(out)), "examples", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAuthConstructorRequiresAuthAndAdmin(t *testing.T) {
	anon, _ := setup(t, true)
	for _, rt := range []struct{ method, path string }{
		{"GET", "/admin/api/auth-constructor"},
		{"POST", "/admin/api/auth-constructor/validate"},
		{"PUT", "/admin/api/auth-constructor"},
		{"POST", "/admin/api/auth-constructor/export"},
		{"GET", "/admin/api/auth-constructor/export.zip"},
	} {
		if rec, _ := anon.send(rt.method, rt.path, map[string]any{"version": 1}); rec.Code != http.StatusUnauthorized {
			t.Errorf("anonymous %s %s: %d", rt.method, rt.path, rec.Code)
		}
	}

	c, _, m := setupMeta(t)
	c.login("admin", "admin@123")
	saved := c.csrf
	c.csrf = ""
	if rec, _ := c.send("PUT", "/admin/api/auth-constructor", map[string]any{"version": 1}); rec.Code != http.StatusForbidden {
		t.Fatalf("save without CSRF: %d", rec.Code)
	}
	if rec, _ := c.send("POST", "/admin/api/auth-constructor/export", map[string]any{"version": 1}); rec.Code != http.StatusForbidden {
		t.Fatalf("export without CSRF: %d", rec.Code)
	}
	c.csrf = saved

	if err := m.PutUser(context.Background(), "admin", "Admin", "editor"); err != nil {
		t.Fatal(err)
	}
	for _, rt := range []struct{ method, path string }{
		{"GET", "/admin/api/auth-constructor"},
		{"POST", "/admin/api/auth-constructor/validate"},
		{"PUT", "/admin/api/auth-constructor"},
		{"POST", "/admin/api/auth-constructor/export"},
		{"GET", "/admin/api/auth-constructor/export.zip"},
	} {
		if rec, out := c.send(rt.method, rt.path, map[string]any{"version": 1}); rec.Code != http.StatusForbidden || out["error"].(map[string]any)["code"] != "forbidden" {
			t.Errorf("editor %s %s: %d %s", rt.method, rt.path, rec.Code, rec.Body)
		}
	}
}

func TestAuthConstructorDefaultsValidationAndConfirmation(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")
	c.noConfirm = true

	rec, out := c.send("GET", "/admin/api/auth-constructor", nil)
	if rec.Code != 200 || out["stored"] != false {
		t.Fatalf("defaults: %d %s", rec.Code, rec.Body)
	}
	def, _ := config.Marshal(adminityRuntimeConfig())
	if out["canonical"] != string(def) {
		t.Fatalf("defaults canonical mismatch:\n%s\n%s", out["canonical"], def)
	}
	schema, _ := out["schema"].(map[string]any)
	if schema["$id"] != "https://github.com/fastygo/auth/blob/main/schema/auth.config.schema.json" {
		t.Fatalf("schema: %v", out["schema"])
	}

	if rec, out := c.send("POST", "/admin/api/auth-constructor/validate", map[string]any{"version": 1, "hash": map[string]any{"rounds": 2}}); rec.Code != 422 || !strings.Contains(rec.Body.String(), "hash.rounds") {
		t.Fatalf("invalid validate: %d %v", rec.Code, out)
	}
	if rec, _ := c.send("POST", "/admin/api/auth-constructor/validate", map[string]any{"version": 1, "unknown": true}); rec.Code != 422 {
		t.Fatalf("unknown key accepted: %d", rec.Code)
	}
	if rec, out := c.send("POST", "/admin/api/auth-constructor/validate", map[string]any{"version": 1}); rec.Code != 200 || out["valid"] != true {
		t.Fatalf("valid: %d %s", rec.Code, rec.Body)
	}

	example := json.RawMessage(exampleConfig(t, "adminity.auth.config.json"))
	if rec, out := c.send("PUT", "/admin/api/auth-constructor", example); rec.Code != 403 || out["error"].(map[string]any)["code"] != "password_confirmation_required" {
		t.Fatalf("save without confirmation: %d %s", rec.Code, rec.Body)
	}
	if rec, out := c.send("GET", "/admin/api/auth-constructor", nil); rec.Code != 200 || out["stored"] != false {
		t.Fatalf("unconfirmed save was stored: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.send("POST", "/admin/api/auth/confirm", map[string]string{"password": "admin@123"}); rec.Code != 200 {
		t.Fatalf("confirm: %d", rec.Code)
	}
	if rec, _ := c.send("PUT", "/admin/api/auth-constructor", map[string]any{"version": 1, "session": map[string]any{"driver": "tape"}}); rec.Code != 422 {
		t.Fatalf("invalid save: %d %s", rec.Code, rec.Body)
	}
	rec, out = c.send("PUT", "/admin/api/auth-constructor", example)
	if rec.Code != 200 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	cfg, err := config.Load(example)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := config.Marshal(cfg)
	if out["canonical"] != string(want) {
		t.Fatalf("saved canonical mismatch")
	}
	rec, out = c.send("GET", "/admin/api/auth-constructor", nil)
	if rec.Code != 200 || out["stored"] != true || out["canonical"] != string(want) {
		t.Fatalf("reload: %d %s", rec.Code, rec.Body)
	}
}

// TestAuthConstructorExportParity is the UI/CLI parity contract: for a given
// config, the constructor export equals export.Build and config.Marshal run
// directly, and the zip carries the same files and manifest.
func buildAuthCLI(t *testing.T) string {
	t.Helper()
	dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/fastygo/auth").Output()
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "fastygo-auth")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/fastygo-auth")
	cmd.Dir = strings.TrimSpace(string(dir))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fastygo-auth: %v: %s", err, out)
	}
	return bin
}

func TestAuthConstructorExportParity(t *testing.T) {
	cli := buildAuthCLI(t)
	dev := true
	c, _ := setup(t, dev)
	c.login("admin", "admin@123")
	options := config.Options{AllowLoopbackHTTP: dev}

	names := []string{"adminity.auth.config.json", "authfly.auth.config.json"}
	if dev {
		names = append(names, "loopback")
	}
	for _, name := range names {
		var raw []byte
		if name == "loopback" {
			local, err := config.Load(exampleConfig(t, "authfly.auth.config.json"))
			if err != nil {
				t.Fatal(err)
			}
			for i := range local.Social.Providers {
				p := &local.Social.Providers[i]
				p.AuthorizeURL = "http://127.0.0.1:8080/authorize"
				p.TokenURL = "http://127.0.0.1:8080/token"
				p.UserinfoURL = "http://127.0.0.1:8080/userinfo"
			}
			raw, err = config.MarshalWithOptions(local, options)
			if err != nil {
				t.Fatal(err)
			}
		} else {
			raw = exampleConfig(t, name)
		}
		cfg, err := config.LoadWithOptions(raw, options)
		if err != nil {
			t.Fatal(err)
		}
		directCanonical, err := config.MarshalWithOptions(cfg, options)
		if err != nil {
			t.Fatal(err)
		}
		directTree, err := export.BuildWithOptions(cfg, options)
		if err != nil {
			t.Fatal(err)
		}
		directJSON, err := json.Marshal(directTree)
		if err != nil {
			t.Fatal(err)
		}

		rec, out := c.send("POST", "/admin/api/auth-constructor/export", json.RawMessage(raw))
		if rec.Code != 200 {
			t.Fatalf("%s preview: %d %s", name, rec.Code, rec.Body)
		}
		if out["canonical"] != string(directCanonical) {
			t.Fatalf("%s canonical differs from config.Marshal", name)
		}
		var body struct {
			Tree json.RawMessage `json:"tree"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		gotTree := map[string]string{}
		if err := json.Unmarshal(body.Tree, &gotTree); err != nil {
			t.Fatal(err)
		}
		if len(gotTree) != len(directTree) {
			t.Fatalf("%s tree has %d files, export.Build has %d", name, len(gotTree), len(directTree))
		}
		for p, b := range directTree {
			if gotTree[p] != string(b) {
				t.Fatalf("%s: %s differs from export.Build", name, p)
			}
		}
		// Re-encoding the response tree must reproduce Tree.MarshalJSON bytes.
		var compact bytes.Buffer
		if err := json.Compact(&compact, body.Tree); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(compact.Bytes(), directJSON) {
			t.Fatalf("%s tree JSON differs from export.Build MarshalJSON", name)
		}

		if rec, _ := c.do("PUT", "/admin/api/auth-constructor", json.RawMessage(raw)); rec.Code != 200 {
			t.Fatalf("%s save: %d %s", name, rec.Code, rec.Body)
		}
		rec, out = c.send("POST", "/admin/api/auth-constructor/export", nil)
		if rec.Code != 200 || out["canonical"] != string(directCanonical) {
			t.Fatalf("%s stored preview: %d", name, rec.Code)
		}
		rec, _ = c.send("GET", "/admin/api/auth-constructor/export.zip", nil)
		if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/zip" {
			t.Fatalf("%s zip: %d", name, rec.Code)
		}
		zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
		if err != nil {
			t.Fatal(err)
		}
		files := map[string][]byte{}
		for _, f := range zr.File {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(rc)
			rc.Close()
			files[f.Name] = b
			if want, ok := directTree[f.Name]; !ok || !bytes.Equal(want, b) {
				t.Fatalf("%s zip entry %s differs from export.Build", name, f.Name)
			}
		}
		if len(files) != len(directTree) {
			t.Fatalf("%s zip has %d files, want %d", name, len(files), len(directTree))
		}
		if !bytes.Equal(files[export.ManifestName], directTree[export.ManifestName]) {
			t.Fatalf("%s zip manifest differs", name)
		}
		var manifest export.Manifest
		if err := json.Unmarshal(files[export.ManifestName], &manifest); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(directCanonical)
		if manifest.ConfigSHA256 != hex.EncodeToString(sum[:]) {
			t.Fatalf("%s manifest configSha256", name)
		}
		for _, f := range manifest.Files {
			h := sha256.Sum256(files[f.Path])
			if hex.EncodeToString(h[:]) != f.SHA256 || len(files[f.Path]) != f.Bytes {
				t.Fatalf("%s manifest mismatch for %s", name, f.Path)
			}
		}
		again, _ := c.send("GET", "/admin/api/auth-constructor/export.zip", nil)
		if !bytes.Equal(again.Body.Bytes(), rec.Body.Bytes()) {
			t.Fatalf("%s zip is not deterministic", name)
		}
		wantZip, err := directTree.Zip()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(rec.Body.Bytes(), wantZip) {
			t.Fatalf("%s zip differs from Tree.Zip", name)
		}
		wantJSON, err := export.ConstructorJSONForWithOptions(cfg, options)
		if err != nil {
			t.Fatal(err)
		}
		preview, _ := c.send("POST", "/admin/api/auth-constructor/export", nil)
		if !bytes.Equal(preview.Body.Bytes(), wantJSON) {
			t.Fatalf("%s export JSON differs from export.ConstructorJSON", name)
		}

		tmp := t.TempDir()
		file := filepath.Join(tmp, "auth.config.json")
		if err := os.WriteFile(file, directCanonical, 0o600); err != nil {
			t.Fatal(err)
		}
		cliArgs := []string{"export", file}
		if dev {
			cliArgs = append(cliArgs, "--allow-loopback-http")
		}
		cliJSON, err := exec.Command(cli, append(append([]string{}, cliArgs...), "--json")...).Output()
		if err != nil {
			t.Fatalf("%s CLI export JSON: %v", name, err)
		}
		if !bytes.Equal(preview.Body.Bytes(), cliJSON) {
			t.Fatalf("%s export JSON differs from fastygo-auth export", name)
		}
		cliZipPath := filepath.Join(tmp, "export.zip")
		if out, err := exec.Command(cli, append(append([]string{}, cliArgs...), "--zip", cliZipPath)...).CombinedOutput(); err != nil {
			t.Fatalf("%s CLI export zip: %v: %s", name, err, out)
		}
		cliZip, err := os.ReadFile(cliZipPath)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(again.Body.Bytes(), cliZip) {
			t.Fatalf("%s export zip differs from fastygo-auth export", name)
		}
	}
}

func TestAuthConstructorSchemaMatchesModule(t *testing.T) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/fastygo/auth").Output()
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(out)), "schema", "auth.config.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(authschema.JSON, want) {
		t.Fatal("schema.JSON differs from schema/auth.config.schema.json")
	}
	got, err := os.ReadFile(filepath.Join("authschema", "auth.config.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, authschema.JSON) {
		t.Fatal("panel/authschema/auth.config.schema.json differs from schema.JSON")
	}
}

// When a tenant has saved nothing, the constructor shows and exports the
// AdminitY defaults, and saving them unchanged keeps the runtime behavior.
func TestAuthConstructorUnchangedSaveKeepsDefaults(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")
	want := adminityRuntimeConfig()
	canonical, err := config.MarshalWithOptions(want, config.Options{AllowLoopbackHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	tree, err := export.BuildWithOptions(want, config.Options{AllowLoopbackHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	wantJSON, err := export.ConstructorJSON(tree, canonical)
	if err != nil {
		t.Fatal(err)
	}
	wantZip, err := tree.Zip()
	if err != nil {
		t.Fatal(err)
	}

	runtime := func() string {
		t.Helper()
		_, opts := c.send("GET", "/admin/api/auth/options", nil)
		_, m := c.send("GET", "/admin/api/meta", nil)
		if rec, _ := c.do("POST", "/admin/api/auth/confirm", map[string]string{"password": "admin@123"}); rec.Code != 200 {
			t.Fatalf("confirm: %d %s", rec.Code, rec.Body)
		}
		rec, status := c.send("GET", "/admin/api/auth/confirm", nil)
		if rec.Code != 200 || status["confirmed"] != true {
			t.Fatalf("confirm status: %d %s", rec.Code, rec.Body)
		}
		exp, err := time.Parse(time.RFC3339, status["expiresAt"].(string))
		if err != nil {
			t.Fatal(err)
		}
		window := time.Until(exp).Round(time.Minute)
		fresh := &client{t: t, h: c.h}
		login, _ := fresh.do("POST", "/admin/api/auth/login", map[string]any{"username": "admin", "password": "admin@123", "remember": true})
		remember := hasRememberCookie(fresh)
		if opts["twoFactor"] != true || opts["passwordReset"] != true || opts["remember"] != true || m["idleTimeoutSeconds"] != float64(1800) || window != 15*time.Minute || login.Code != 200 || !remember {
			t.Fatalf("runtime is not using AdminitY defaults: options=%v idle=%v confirm=%v login=%d remember=%v", opts, m["idleTimeoutSeconds"], window, login.Code, remember)
		}
		b, _ := json.Marshal(map[string]any{
			"options":       opts,
			"idle":          m["idleTimeoutSeconds"],
			"confirmWindow": window.String(),
			"login":         login.Code,
			"remember":      remember,
		})
		return string(b)
	}
	checkExports := func(stage string) {
		t.Helper()
		preview, _ := c.send("POST", "/admin/api/auth-constructor/export", nil)
		if preview.Code != 200 || !bytes.Equal(preview.Body.Bytes(), wantJSON) {
			t.Fatalf("%s preview: %d %s", stage, preview.Code, preview.Body)
		}
		z, _ := c.send("GET", "/admin/api/auth-constructor/export.zip", nil)
		if z.Code != 200 || !bytes.Equal(z.Body.Bytes(), wantZip) {
			t.Fatalf("%s zip does not contain the AdminitY defaults: %d", stage, z.Code)
		}
	}

	before := runtime()
	rec, out := c.send("GET", "/admin/api/auth-constructor", nil)
	if rec.Code != 200 || out["stored"] != false || out["canonical"] != string(canonical) {
		t.Fatalf("unsaved constructor config: %d %s", rec.Code, rec.Body)
	}
	checkExports("before save")

	rec, out = c.do("PUT", "/admin/api/auth-constructor", json.RawMessage([]byte(out["canonical"].(string))))
	if rec.Code != 200 || out["stored"] != true || out["canonical"] != string(canonical) {
		t.Fatalf("save unchanged config: %d %s", rec.Code, rec.Body)
	}
	if after := runtime(); after != before {
		t.Fatalf("runtime changed after unchanged save:\nbefore %s\nafter  %s", before, after)
	}
	checkExports("after save")
}
