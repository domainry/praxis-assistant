package middleware

import (
	"net/http"

	identityhttp "github.com/domainry/domainry-identity-sdk/httpmiddleware"
)

// RequirePermission protects one business operation with its exact model
// Permission. Engine methods still enforce data scope and record policy.
func RequirePermission(permission string, next http.Handler) http.Handler {
	return identityhttp.RequirePermission(permission, next)
}
