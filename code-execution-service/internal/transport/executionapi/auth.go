package executionapi

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

func (handler *Handler) requireToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		const prefix = "Bearer "
		authorization := request.Header.Get("Authorization")
		if !strings.HasPrefix(authorization, prefix) ||
			subtle.ConstantTimeCompare(
				[]byte(strings.TrimPrefix(authorization, prefix)),
				[]byte(handler.token),
			) != 1 {
			writeJSONError(writer, http.StatusUnauthorized, "authentication required")
			return
		}
		next.ServeHTTP(writer, request)
	})
}
