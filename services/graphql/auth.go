package graphql

import (
	"context"
	"net/http"
	"strings"

	"github.com/akash1723tripathi/go-microservices/auth"
)

type viewerKey struct{}

// viewer is who is making the request, resolved once per HTTP request.
type viewer struct {
	claims       *auth.Claims // nil when anonymous or the token is invalid
	invalidToken bool         // a token was sent but failed verification
}

// AuthMiddleware reads `Authorization: Bearer <token>` and stores the verified
// caller in the request context. Requests without a token stay anonymous; a bad
// token is remembered so protected fields can answer UNAUTHENTICATED (letting
// clients know to refresh) instead of silently treating the caller as anonymous.
func AuthMiddleware(signer *auth.Signer, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := viewer{}
		if header := r.Header.Get("Authorization"); header != "" {
			token, ok := strings.CutPrefix(header, "Bearer ")
			claims, err := signer.ParseAccessToken(strings.TrimSpace(token))
			if !ok || err != nil {
				v.invalidToken = true
			} else {
				v.claims = claims
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), viewerKey{}, v)))
	})
}

func viewerFrom(ctx context.Context) viewer {
	v, _ := ctx.Value(viewerKey{}).(viewer)
	return v
}

// optionalUser returns the caller's claims, nil for anonymous callers, or an
// error when an invalid token was sent.
func optionalUser(ctx context.Context) (*auth.Claims, error) {
	v := viewerFrom(ctx)
	if v.invalidToken {
		return nil, errUnauthenticated("access token is invalid or expired")
	}
	return v.claims, nil
}

func requireUser(ctx context.Context) (*auth.Claims, error) {
	claims, err := optionalUser(ctx)
	if err != nil {
		return nil, err
	}
	if claims == nil {
		return nil, errUnauthenticated("sign in required")
	}
	return claims, nil
}

func requireAdmin(ctx context.Context) (*auth.Claims, error) {
	claims, err := requireUser(ctx)
	if err != nil {
		return nil, err
	}
	if claims.Role != auth.RoleAdmin {
		return nil, errForbidden()
	}
	return claims, nil
}

// canSeeAccount: owners see their own account, admins see everyone's.
func canSeeAccount(claims *auth.Claims, accountID string) bool {
	return claims != nil && (claims.Role == auth.RoleAdmin || claims.AccountID == accountID)
}
