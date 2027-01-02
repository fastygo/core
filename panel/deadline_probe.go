package panel

import "net/http"

// ReadDeadlineProbe, when set, is called with the ResponseWriter seen by
// mounted handlers. Tests use it to check read deadline support.
// It is nil in production.
var ReadDeadlineProbe func(http.ResponseWriter)
