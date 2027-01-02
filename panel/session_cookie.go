package panel

import (
	"net/http"
	"reflect"
	"unsafe"

	"go.laravel.com/config"
	"go.laravel.com/session"
	"go.laravel.com/web"
)

// staleGuestCookieMiddleware stops a guest response from putting an old
// session cookie back in the browser.
//
// The sign-in page requests /auth/options while the visitor is still a guest.
// If that response is delivered after login rotates the session, its
// Set-Cookie repeats the guest ID and replaces the authenticated cookie.
// The next request then looks signed out. A guest response that would only
// refresh the same ID does not need to set the cookie again: the browser
// already has it, and the server still extends the stored session.
// Authenticated responses still refresh the cookie, so an active session
// does not lose its cookie Max-Age.
type staleGuestCookieMiddleware struct{}

func (staleGuestCookieMiddleware) Handle(r *web.Request, next web.Next) *web.Response {
	name := config.From(r).Session.Cookie
	incoming := ""
	if c, err := r.Cookie(name); err == nil {
		incoming = c.Value
	}
	res := next(r)
	if res == nil || incoming == "" || sessionHasUser(r) {
		return res
	}
	cookies := res.Cookies()
	kept := make([]*http.Cookie, 0, len(cookies))
	for _, c := range cookies {
		if c != nil && c.Name == name && c.Value == incoming && c.MaxAge >= 0 {
			continue
		}
		kept = append(kept, c)
	}
	if len(kept) != len(cookies) {
		replaceResponseCookies(res, kept)
	}
	return res
}

func sessionHasUser(r *web.Request) bool {
	if !r.HasSession() {
		return false
	}
	s := r.Session()
	if s == nil {
		return false
	}
	user, ok := s.Value[string](session.UserIDKey)
	return ok && user != ""
}

func replaceResponseCookies(res *web.Response, cookies []*http.Cookie) {
	field := reflect.ValueOf(res).Elem().FieldByName("cookies")
	if !field.IsValid() || !field.CanAddr() {
		return
	}
	ptr := (*[]*http.Cookie)(unsafe.Pointer(field.UnsafeAddr()))
	*ptr = cookies
}
