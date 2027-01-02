package panel_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fastygo/server/pkg/requestbody"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/panel"
)

type deadlineObservation struct {
	mu     sync.Mutex
	errors []error
}

func (o *deadlineObservation) record(w http.ResponseWriter) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.errors = append(o.errors, requestbody.CheckDeadlineSupport(w))
}

func (o *deadlineObservation) take() []error {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := o.errors
	o.errors = nil
	return out
}

func observeDeadlines(t *testing.T) *deadlineObservation {
	t.Helper()
	o := &deadlineObservation{}
	panel.ReadDeadlineProbe = o.record
	t.Cleanup(func() { panel.ReadDeadlineProbe = nil })
	return o
}

func authenticateRequest(c *client, req *http.Request) {
	for _, ck := range c.cookies {
		if ck != nil && ck.MaxAge >= 0 && ck.Value != "" {
			req.AddCookie(ck)
		}
	}
	req.Header.Set("X-CSRF-Token", c.csrf)
}

func TestDeadlineSupportOnEveryStreamedRouteGroup(t *testing.T) {
	c, p := setup(t, true)
	if code := c.login("admin", "admin@123"); code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}
	o := observeDeadlines(t)
	var moduleCalls int
	p.HandleAPI("deadline-test", "POST /api/modules/deadline-test", func(w http.ResponseWriter, r *http.Request, _ panel.Session) {
		moduleCalls++
		o.record(w)
		var body map[string]any
		if err := panel.DecodeJSON(w, r, &body, false, 0); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	var pluginCalls int
	p.RegisterPlugin(panel.ExternalPlugin{Name: "deadline-test", Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pluginCalls++
		o.record(w)
		var body map[string]any
		if err := panel.DecodeJSON(w, r, &body, false, 0); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})})

	srv := httptest.NewServer(c.h)
	defer srv.Close()
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	send := func(method, path, contentType, body string) (int, string, []error) {
		t.Helper()
		o.take()
		req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Accept", "application/json, text/event-stream")
		authenticateRequest(c, req)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(data), o.take()
	}

	jsonBody := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	smallUpload, uploadType := uploadMultipart(t, 64)
	streamed := []struct {
		group, method, path, contentType, body string
		want                                   int
	}{
		{"panel", "POST", "/admin/api/markdown/preview", "application/json", jsonBody(map[string]any{"markdown": "hello"}), http.StatusOK},
		{"panel", "PATCH", "/admin/api/settings", "application/json", "{}", 0},
		{"uploads", "POST", "/admin/api/uploads", uploadType, string(smallUpload), http.StatusCreated},
		{"imports", "POST", "/admin/api/resources/sales/contacts/import.csv", "text/csv", "name,company\nProbe,Beta\n", http.StatusOK},
		{"mounted REST", "POST", "/admin/api/modules/deadline-test", "application/json", "{}", http.StatusNoContent},
		{"mounted REST", "POST", "/admin/api/plugins/ext/deadline-test", "application/json", "{}", http.StatusNoContent},
		{"mounted REST", "POST", "/admin/api/resources/sales/contacts/records", "application/json", jsonBody(map[string]any{"data": map[string]any{"name": "Probe", "company": "Beta"}}), http.StatusCreated},
		{"MCP", "POST", "/mcp", "application/json", jsonBody(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}), http.StatusOK},
	}
	for _, tc := range streamed {
		status, body, errs := send(tc.method, tc.path, tc.contentType, tc.body)
		if len(errs) == 0 {
			t.Errorf("%s: %s %s did not reach the handler: %d %s", tc.group, tc.method, tc.path, status, body)
		}
		for _, err := range errs {
			if err != nil {
				t.Errorf("%s: %s %s: %v", tc.group, tc.method, tc.path, err)
			}
		}
		if tc.want != 0 && status != tc.want {
			t.Errorf("%s: %s %s: got %d, want %d; %s", tc.group, tc.method, tc.path, status, tc.want, body)
		}
	}
	if moduleCalls != 1 || pluginCalls != 1 {
		t.Errorf("mounted REST calls: module=%d plugin=%d", moduleCalls, pluginCalls)
	}

	// Only these auth routes use fgauth.BufferedHandler, because they finalize
	// the session or the remember-me cookie before Laravel Go saves the session.
	authOnlyBuffered := []string{
		"/admin/api/auth/{path...}",
		"/admin/api/auth",
		"/admin/api/profile",
		"/admin/api/profile/{path...}",
		"/admin/api/tenant",
		"/admin/api/plugins/impersonate",
		"/admin/api/plugins/impersonate/{path...}",
		"/auth/{provider}/callback",
		"/admin/two-factor-challenge",
		"/admin/reset-password/{token}",
	}
	list, ok := mountedTestRoutes[p]
	if !ok {
		t.Fatal("mounted routes were not recorded")
	}
	wildcard := regexp.MustCompile("[{][^}]+[}]")
	var buffered []string
	seen := map[string]bool{}
	for _, route := range list() {
		if seen[route.URI] {
			continue
		}
		seen[route.URI] = true
		// Framework storage routes are not part of the panel.
		if route.URI == "/storage/private/local/{path...}" || route.URI == "/storage/{path...}" {
			continue
		}
		path := wildcard.ReplaceAllString(route.URI, "probe")
		method := http.MethodGet
		if len(route.Methods) > 0 && !slices.Contains(route.Methods, http.MethodGet) {
			method = route.Methods[0]
		}
		status, body, errs := send(method, path, "application/json", "")
		if len(errs) == 0 {
			t.Errorf("mounted route %s %s did not reach the probe: %d %s", method, route.URI, status, body)
			continue
		}
		unsupported := false
		for _, err := range errs {
			switch {
			case err == nil:
			case errors.Is(err, http.ErrNotSupported):
				unsupported = true
			default:
				t.Errorf("%s %s: %v", method, route.URI, err)
			}
		}
		if unsupported {
			buffered = append(buffered, route.URI)
		}
	}
	slices.Sort(buffered)
	want := slices.Clone(authOnlyBuffered)
	slices.Sort(want)
	if !slices.Equal(buffered, want) {
		t.Errorf("buffered routes: got %q, want %q", buffered, want)
	}
}

func TestCustomSocialCallbackIsBufferedAuthRoute(t *testing.T) {
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	env := openTestAuthEnv(t, true)
	p := panel.New(svc, openMeta(t, ":memory:"), panel.Config{Dev: true, Users: env.users, Tokens: env.tokens})
	panel.AddCustomSocialCallbackForTest(p, "/custom-social-callback")
	h := mountTestPanel(t, p, env)
	srv := httptest.NewServer(h)
	defer srv.Close()
	o := observeDeadlines(t)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(srv.URL + "/custom-social-callback")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	errs := o.take()
	if len(errs) == 0 {
		t.Fatalf("custom callback did not reach the probe: %d", resp.StatusCode)
	}
	for _, err := range errs {
		if !errors.Is(err, http.ErrNotSupported) {
			t.Errorf("custom social callback should be buffered, got %v", err)
		}
	}
}

func uploadMultipart(t *testing.T, size int) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "large.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(bytes.Repeat([]byte("ordinary upload data "), size/21+1)[:size]); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), mw.FormDataContentType()
}

func TestStalledUploadIsCutWithRequestTimeout(t *testing.T) {
	c := setupBodyLimits(t, panel.Config{BodyDeadlines: panel.BodyDeadlines{
		RequestBodyIdleTimeout:    300 * time.Millisecond,
		RequestBodyWindow:         5 * time.Second,
		SnapshotImportIdleTimeout: 10 * time.Second,
	}})
	srv := httptest.NewServer(c.h)
	defer srv.Close()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(8 * time.Second)); err != nil {
		t.Fatal(err)
	}
	body, contentType := uploadMultipart(t, 4096)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/admin/api/uploads", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", contentType)
	authenticateRequest(c, req)
	crlf := string([]byte{13, 10})
	fmt.Fprintf(conn, "POST /admin/api/uploads HTTP/1.1%sHost: %s%sContent-Length: %d%s", crlf, req.URL.Host, crlf, len(body), crlf)
	if err := req.Header.Write(conn); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, crlf); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write(body[:1024]); err != nil {
		t.Fatal(err)
	}
	// Keep the connection open without sending the rest of the upload.
	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, req)
	if err != nil {
		t.Fatalf("no response to stalled upload: %v", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusRequestTimeout {
		t.Fatalf("stalled upload: got %d, want 408; %s", resp.StatusCode, data)
	}
	if !bytes.Contains(data, []byte("request_body_timeout")) {
		t.Errorf("stalled upload response: %s", data)
	}
	if _, err := reader.ReadByte(); err == nil {
		t.Error("server kept the stalled upload connection open")
	} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
		t.Error("server did not cut the stalled upload connection")
	}
}

func TestLargeUploadPassesWithReadDeadlines(t *testing.T) {
	c := setupBodyLimits(t, panel.Config{BodyDeadlines: panel.BodyDeadlines{RequestBodyIdleTimeout: 5 * time.Second}})
	srv := httptest.NewServer(c.h)
	defer srv.Close()
	const size = 3 << 20
	body, contentType := uploadMultipart(t, size)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/admin/api/uploads", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", contentType)
	authenticateRequest(c, req)
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("large upload: got %d, want 201; %s", resp.StatusCode, data)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("large upload response: %s", data)
	}
}
