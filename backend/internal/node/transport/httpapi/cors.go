package httpapi

import (
	"net/http"
	"strings"
)

const (
	corsAllowedMethods = "GET, POST, PUT, PATCH, DELETE, OPTIONS"
	corsAllowedHeaders = "Content-Type, X-Avari-CSRF, X-Avari-Request, X-Avari-Owner, X-Avari-Challenge, Authorization"
	corsMaxAge         = "600"
)

func (a *AuthService) originTrusted(origin string) bool {
	if a == nil || origin == "" || len(a.Origins) == 0 {
		return false
	}
	_, ok := a.Origins[origin]
	return ok
}

func appendVary(w http.ResponseWriter, value string) {
	for _, header := range w.Header().Values("Vary") {
		for _, part := range strings.Split(header, ",") {
			if strings.EqualFold(strings.TrimSpace(part), value) {
				return
			}
		}
	}
	w.Header().Add("Vary", value)
}

func corsMethodAllowed(method string) bool {
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return true
	default:
		return false
	}
}

// CORS applies the contract CORS policy for Auth.TrustedOrigins. Trusted
// browser origins receive credentialed CORS headers and preflight responses;
// untrusted origins never receive CORS headers and their preflights fail.
func (a *AuthService) CORS(next http.Handler) http.Handler {
	if next == nil {
		next = http.NotFoundHandler()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "" {
			next.ServeHTTP(w, r)
			return
		}
		appendVary(w, "Origin")
		preflight := r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != ""
		if !a.originTrusted(origin) {
			if preflight {
				writeAuthError(w, http.StatusForbidden, "forbidden", "untrusted origin")
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		if preflight {
			if !corsMethodAllowed(r.Header.Get("Access-Control-Request-Method")) {
				writeAuthError(w, http.StatusForbidden, "forbidden", "untrusted method")
				return
			}
			w.Header().Set("Access-Control-Allow-Methods", corsAllowedMethods)
			w.Header().Set("Access-Control-Allow-Headers", corsAllowedHeaders)
			w.Header().Set("Access-Control-Max-Age", corsMaxAge)
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
