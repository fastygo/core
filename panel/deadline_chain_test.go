package panel_test

import (
	"bytes"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fastygo/core/panel"
)

func deadlineError(w http.ResponseWriter) error {
	err := http.NewResponseController(w).SetReadDeadline(time.Now().Add(time.Second))
	if err == nil {
		_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
	}
	return err
}

func TestReadDeadlineThroughRawUploadRoute(t *testing.T) {
	c, _ := setup(t, true)
	if code := c.login("admin", "admin@123"); code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}
	var got error
	called := false
	panel.ReadDeadlineProbe = func(w http.ResponseWriter) {
		called = true
		got = deadlineError(w)
	}
	t.Cleanup(func() { panel.ReadDeadlineProbe = nil })

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "probe.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte("probe"))
	_ = mw.Close()

	srv := httptest.NewServer(c.h)
	defer srv.Close()
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/admin/api/uploads", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-CSRF-Token", c.csrf)
	for _, ck := range c.cookies {
		if ck != nil && ck.Value != "" {
			req.AddCookie(ck)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if !called {
		t.Fatalf("upload handler was not reached: status %d", resp.StatusCode)
	}
	if errors.Is(got, http.ErrNotSupported) {
		t.Fatal("SetReadDeadline returned ErrNotSupported through the raw upload route")
	}
	if got != nil {
		t.Fatalf("SetReadDeadline through the raw upload route: %v", got)
	}
}
