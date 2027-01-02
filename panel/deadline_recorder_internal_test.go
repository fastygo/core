package panel

import (
	"net/http/httptest"
	"time"
)

type internalDeadlineRecorder struct {
	*httptest.ResponseRecorder
}

func (internalDeadlineRecorder) SetReadDeadline(time.Time) error { return nil }
