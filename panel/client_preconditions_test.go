package panel_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
)

var (
	recordWritePath = regexp.MustCompile(`/admin/api/resources/[^/]+/[^/]+/(records(/[^/]+)?(/actions/[^/]+)?|bulk|import.csv|actions/[^/]+|bulk-actions/[^/]+)$`)
	roleWritePath   = regexp.MustCompile(`/admin/api/roles/([^/]+)$`)
	userWritePath   = regexp.MustCompile(`/admin/api/users/([^/]+)$`)
)

// addUIPreconditions makes the shared test client behave like the current panel UI:
// record writes carry the tenant the session is in, and role/user updates carry If-Match
// of the stored state. Tests of stale pages set raw and send their own headers.
func (c *client) addUIPreconditions(req *http.Request) {
	path := req.URL.Path
	if req.Header.Get("X-Adminity-Tenant") == "" && (strings.Contains(path, "/api/auth/confirm") || !strings.Contains(path, "/api/auth/")) {
		if cur := c.currentTenant(); cur != "" {
			req.Header.Set("X-Adminity-Tenant", cur)
		}
	}
	if req.Header.Get("If-Match") != "" || req.Method != "PUT" && req.Method != "DELETE" {
		return
	}
	if m := roleWritePath.FindStringSubmatch(path); m != nil {
		if tag := c.lookupETag("roles", "name", m[1]); tag != "" {
			req.Header.Set("If-Match", `"`+tag+`"`)
		}
	} else if m := userWritePath.FindStringSubmatch(path); m != nil {
		if tag := c.lookupETag("users", "username", m[1]); tag != "" {
			req.Header.Set("If-Match", `"`+tag+`"`)
		}
	}
}

func (c *client) rawGet(path string) map[string]any {
	req := httptest.NewRequest("GET", path, nil)
	for _, ck := range c.cookies {
		if ck != nil && ck.MaxAge >= 0 && ck.Value != "" {
			req.AddCookie(ck)
		}
	}
	if c.cookie != nil && (c.cookies == nil || c.cookies[c.cookie.Name] == nil) {
		req.AddCookie(c.cookie)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

func (c *client) currentTenant() string {
	m := c.rawGet("/admin/api/meta")
	tn, _ := m["tenancy"].(map[string]any)
	cur, _ := tn["current"].(map[string]any)
	id, _ := cur["id"].(string)
	return id
}

func (c *client) lookupETag(list, key, name string) string {
	m := c.rawGet("/admin/api/roles")
	items, _ := m[list].([]any)
	for _, it := range items {
		row, _ := it.(map[string]any)
		if row[key] == name {
			tag, _ := row["etag"].(string)
			return tag
		}
	}
	return ""
}
