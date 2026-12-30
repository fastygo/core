package panel_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/panel"
)

// generatedBody produces a large body without allocating it.
type generatedBody struct{ remaining int64 }

func (g *generatedBody) Read(b []byte) (int, error) {
	if g.remaining <= 0 {
		return 0, io.EOF
	}
	n := int64(len(b))
	if n > g.remaining {
		n = g.remaining
	}
	clear(b[:n])
	g.remaining -= n
	return int(n), nil
}

type countingBody struct {
	io.ReadCloser
	n *atomic.Int64
}

func (b countingBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.n.Add(int64(n))
	return n, err
}

func TestChunkedUploadOverDefaultLimitIsRejected(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	p := panel.New(svc, openMeta(t, ":memory:"), panel.Config{Dev: true, Media: st})
	if err := p.SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}
	h := p.Handler()
	c := &client{t: t, h: h}
	c.login("admin", "admin@123")

	var consumed atomic.Int64
	var sawChunked atomic.Bool
	finished := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawChunked.Store(r.ContentLength == -1 && len(r.TransferEncoding) == 1 && r.TransferEncoding[0] == "chunked")
		r.Body = countingBody{ReadCloser: r.Body, n: &consumed}
		h.ServeHTTP(w, r)
		finished <- struct{}{}
	}))
	defer srv.Close()

	const size = 40 << 20
	head := append([]byte("--testboundary\r\nContent-Disposition: form-data; name=\"file\"; filename=\"big.png\"\r\nContent-Type: image/png\r\n\r\n"), pngBytes...)
	body := io.MultiReader(bytes.NewReader(head), &generatedBody{remaining: size}, bytes.NewBufferString("\r\n--testboundary--\r\n"))
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/admin/api/uploads", body)
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = -1
	req.Header.Del("Content-Length")
	req.Header.Set("Content-Type", "multipart/form-data; boundary=testboundary")
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	req.Header.Set("X-CSRF-Token", c.csrf)

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	msg, _ := io.ReadAll(res.Body)
	<-finished
	runtime.ReadMemStats(&after)

	if !sawChunked.Load() {
		t.Fatal("request was not sent chunked without Content-Length")
	}
	if res.StatusCode != http.StatusRequestEntityTooLarge || !bytes.Contains(msg, []byte("25 MB")) {
		t.Fatalf("chunked oversized upload: %d %s", res.StatusCode, msg)
	}
	// The body cap allows 64 KiB of multipart framing beyond the file limit.
	if got, max := consumed.Load(), panel.DefaultMaxUploadBytes+64<<10+(1<<20); got > max {
		t.Fatalf("server read %d bytes, want at most %d of %d", got, max, size)
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated >= uint64(panel.DefaultMaxUploadBytes) {
		t.Fatalf("allocated %d bytes; the oversized upload should not be buffered", allocated)
	}
	if blobs, err := st.ListBlobs(ctx); err != nil || len(blobs) != 0 {
		t.Fatalf("rejected upload stored blobs: %v, %v", blobs, err)
	}
}
