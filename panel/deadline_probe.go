package panel

import "net/http"

// ReadDeadlineProbe, when set, is called with the ResponseWriter of upload and
// CSV import handlers. Tests use it to check SetReadDeadline on raw routes.
// It is nil in production.
var ReadDeadlineProbe func(http.ResponseWriter)
