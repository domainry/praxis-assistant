package middleware

import (
	"net/http"
	"strings"

	"github.com/domainry/domainry-foundation/telemetry"
)

// RecordMatchedRoute shares the project mux's selected template with Runtime's
// outer HTTP instrumentation, which can be observing a different request copy.
func RecordMatchedRoute(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			// Routes register with explicit methods. Some ServeMux redirects
			// have a path instead of a registered template.
			method, pattern, found := strings.Cut(r.Pattern, " ")
			if found && (method == r.Method || method == http.MethodGet && r.Method == http.MethodHead) {
				telemetry.RecordHTTPRoute(r, pattern)
			}
		}()
		mux.ServeHTTP(w, r)
	})
}
