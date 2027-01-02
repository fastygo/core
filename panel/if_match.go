package panel

import (
	"net/http"
	"strings"
)

// ifMatch reads the entity tag from If-Match: "" when absent, "*" for any, otherwise the bare tag.
func ifMatch(r *http.Request) string {
	v := strings.TrimSpace(r.Header.Get("If-Match"))
	if v == "" || v == "*" {
		return v
	}
	v = strings.TrimPrefix(v, "W/")
	return strings.Trim(v, `"`)
}
