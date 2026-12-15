// Package middleware owns the project HTTP authentication and authorization boundary.
package middleware

import (
	"net/http"
	"strings"

	"github.com/domainry/domainry-foundation/httpresponse"
	identitysdk "github.com/domainry/domainry-identity-sdk"
	identityhttp "github.com/domainry/domainry-identity-sdk/httpmiddleware"
)

// RequireAuthenticated accepts only a signed-in user in a business workspace.
// Runtime owns credential verification and password changes.
func RequireAuthenticated(next http.Handler) http.Handler {
	if next == nil {
		return identityhttp.RequireAuthenticated(nil)
	}
	return identityhttp.RequireAuthenticated(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, _ := identitysdk.RequestIdentityFromContext(r.Context())
		principal := identity.Principal
		switch {
		case strings.TrimSpace(principal.UserID) == "":
			httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusUnauthorized, Code: "auth.token_required"})
		case strings.TrimSpace(principal.TenantID) == "":
			httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusForbidden, Code: "backend.tenant_scope_required"})
		case principal.MustChangePassword:
			httpresponse.WriteError(w, r, httpresponse.Failure{Status: http.StatusForbidden, Code: "auth.password_change_required"})
		default:
			next.ServeHTTP(w, r)
		}
	}))
}
