package panel

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/fastygo/server/pkg/httpapi"
	"github.com/fastygo/server/pkg/requestbody"
)

// BodyDeadlines are the progress-based request body deadlines.
// Zero values select the defaults of fastygo/server.
type BodyDeadlines struct {
	RequestBodyIdleTimeout    time.Duration
	RequestBodyWindow         time.Duration
	RequestBodyMinBytes       int64
	SnapshotImportIdleTimeout time.Duration
	SnapshotImportWindow      time.Duration
	SnapshotImportMinBytes    int64
}

type bufferedBodyKey struct{}
type bodyStateKey struct{}

func isBufferedBody(r *http.Request) bool {
	v, _ := r.Context().Value(bufferedBodyKey{}).(bool)
	return v
}

func (p *Panel) requestBodyOptions(maxBytes int64) requestbody.Options {
	d := p.cfg.BodyDeadlines
	return requestbody.Options{
		MaxBytes:    maxBytes,
		IdleTimeout: d.RequestBodyIdleTimeout,
		Window:      d.RequestBodyWindow,
		MinBytes:    d.RequestBodyMinBytes,
		Logger:      p.log,
	}
}

func (p *Panel) importBodyOptions() requestbody.Options {
	d := p.cfg.BodyDeadlines
	o := requestbody.Options{
		MaxBytes:    p.maxSnapshotBytes(),
		IdleTimeout: d.SnapshotImportIdleTimeout,
		Window:      d.SnapshotImportWindow,
		MinBytes:    d.SnapshotImportMinBytes,
		Logger:      p.log,
	}
	if o.IdleTimeout == 0 {
		o.IdleTimeout = httpapi.DefaultSnapshotImportIdleTimeout
	}
	if o.Window == 0 {
		o.Window = httpapi.DefaultSnapshotImportWindow
	}
	if o.MinBytes == 0 {
		o.MinBytes = httpapi.DefaultSnapshotImportMinBytes
	}
	return o
}

// Validate checks that the deadline settings are not negative.
func (d BodyDeadlines) Validate() error {
	return errors.Join(
		requestbody.Options{IdleTimeout: d.RequestBodyIdleTimeout, Window: d.RequestBodyWindow, MinBytes: d.RequestBodyMinBytes}.Validate(),
		requestbody.Options{IdleTimeout: d.SnapshotImportIdleTimeout, Window: d.SnapshotImportWindow, MinBytes: d.SnapshotImportMinBytes}.Validate(),
	)
}

// streamedBody applies the server's body reader the first time a handler reads
// the body. Handlers can instead take the original body and call the server
// helper themselves.
type streamedBody struct {
	p        *Panel
	w        http.ResponseWriter
	original io.ReadCloser
	req      *http.Request
	reader   io.ReadCloser
	opened   bool
	openErr  error
	failure  error
}

func bodyState(r *http.Request) *streamedBody {
	b, _ := r.Context().Value(bodyStateKey{}).(*streamedBody)
	return b
}

func (b *streamedBody) record(err error) error {
	if err == nil {
		return nil
	}
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		b.failure = err
		return err
	}
	if b.req != nil {
		code := httpapi.ClassifyError(context.Background(), err)
		if errors.Is(err, http.ErrNotSupported) || code == http.StatusRequestTimeout {
			b.failure = err
		}
	}
	return err
}

func withOriginalBody(r *http.Request, original io.ReadCloser, fn func() error) error {
	saved := r.Body
	r.Body = original
	err := fn()
	r.Body = saved
	return err
}

func (b *streamedBody) open(w http.ResponseWriter, r *http.Request, opts requestbody.Options) (io.ReadCloser, error) {
	if b.opened {
		return b.reader, b.openErr
	}
	b.opened = true
	b.openErr = withOriginalBody(r, b.original, func() error {
		var err error
		rd, err := requestbody.Reader(w, r, opts)
		if err == nil {
			b.reader = rd
		}
		return err
	})
	if b.openErr != nil {
		b.record(b.openErr)
		return nil, b.openErr
	}
	return b.reader, nil
}

func (b *streamedBody) Read(p []byte) (int, error) {
	rd, err := b.open(b.w, b.req, b.p.requestBodyOptions(b.p.maxRequestBytes()))
	if err != nil {
		return 0, err
	}
	n, err := rd.Read(p)
	return n, b.record(err)
}

func (b *streamedBody) Close() error {
	if b.reader != nil {
		return b.reader.Close()
	}
	return nil
}

// openBody assigns a bounded reader to r.Body on streamed routes.
// Buffered auth routes keep the size limit applied by limitRequestBody.
func (p *Panel) openBody(w http.ResponseWriter, r *http.Request, opts requestbody.Options) error {
	b := bodyState(r)
	if b == nil {
		return nil
	}
	if _, err := b.open(w, r, opts); err != nil {
		return err
	}
	r.Body = trackedBody{b}
	return nil
}

type trackedBody struct{ b *streamedBody }

func (t trackedBody) Read(p []byte) (int, error) {
	if t.b.reader == nil {
		if t.b.openErr != nil {
			return 0, t.b.openErr
		}
		return 0, http.ErrBodyReadAfterClose
	}
	n, err := t.b.reader.Read(p)
	return n, t.b.record(err)
}

func (t trackedBody) Close() error { return t.b.Close() }

func decodeBody(w http.ResponseWriter, r *http.Request, v any, allowEmpty bool, maxBytes int64) (bool, error) {
	b := bodyState(r)
	if b == nil {
		return false, nil
	}
	opts := b.p.requestBodyOptions(b.p.maxRequestBytes())
	if maxBytes > 0 && maxBytes < opts.MaxBytes {
		opts.MaxBytes = maxBytes
	}
	opts.AllowEmpty = allowEmpty
	if b.opened {
		err := http.ErrBodyReadAfterClose
		return true, err
	}
	b.opened = true
	err := withOriginalBody(r, b.original, func() error {
		return requestbody.DecodeJSON(w, r, opts, v)
	})
	return true, b.record(err)
}

// DecodeJSON decodes a module route's JSON body with the panel's request body
// limits and progress deadlines. maxBytes can lower the panel limit; zero uses
// the panel limit.
func DecodeJSON(w http.ResponseWriter, r *http.Request, v any, allowEmpty bool, maxBytes int64) error {
	handled, err := decodeBody(w, r, v, allowEmpty, maxBytes)
	if handled {
		return err
	}
	return decodeBuffered(w, r, v, maxBytes)
}

func writeBodyFailure(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	var maxErr *http.MaxBytesError
	switch {
	case errors.As(err, &maxErr):
		writeErr(w, http.StatusRequestEntityTooLarge, httpapi.ErrorCodePayloadTooLarge, "The request body is too large.")
		return true
	case errors.Is(err, http.ErrNotSupported):
		w.Header().Set("Connection", "close")
		writeErr(w, http.StatusInternalServerError, httpapi.ErrorCodeBodyDeadlineUnsupported, "The server cannot enforce request body read deadlines.")
		return true
	case httpapi.ClassifyError(context.Background(), err) == http.StatusRequestTimeout:
		w.Header().Set("Connection", "close")
		writeErr(w, http.StatusRequestTimeout, httpapi.ErrorCodeRequestBodyTimeout, "The request body was not received in time.")
		return true
	}
	return false
}

// decodeBuffered decodes JSON on the small buffered auth routes, whose body
// limitRequestBody already caps.
func decodeBuffered(w http.ResponseWriter, r *http.Request, v any, maxBytes int64) error {
	body := r.Body
	if body == nil {
		body = http.NoBody
	}
	if maxBytes > 0 {
		body = http.MaxBytesReader(w, body, maxBytes)
	}
	return json.NewDecoder(body).Decode(v)
}

func (p *Panel) readMCPBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	rd, err := requestbody.Reader(w, r, p.requestBodyOptions(p.maxRequestBytes()))
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(rd)
	closeErr := rd.Close()
	if err == nil {
		err = closeErr
	}
	return body, err
}
