package graphql

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/akash1723tripathi/go-microservices/auth"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

func viewerForHeader(t *testing.T, signer *auth.Signer, header string) context.Context {
	t.Helper()
	var got context.Context
	h := AuthMiddleware(signer, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Context() }))
	req := httptest.NewRequest(http.MethodPost, "/graphql", nil)
	if header != "" {
		req.Header.Set("Authorization", header)
	}
	h.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

func errCode(err error) string {
	if e, ok := err.(*gqlerror.Error); ok {
		code, _ := e.Extensions["code"].(string)
		return code
	}
	return ""
}

func TestAuthMiddlewareAndGuards(t *testing.T) {
	signer, _ := auth.NewSigner("0123456789abcdef0123456789abcdef")
	customerToken, _, _ := signer.IssueAccessToken("cust1", auth.RoleCustomer)
	adminToken, _, _ := signer.IssueAccessToken("admin1", auth.RoleAdmin)

	anon := viewerForHeader(t, signer, "")
	if c, err := optionalUser(anon); c != nil || err != nil {
		t.Fatalf("anonymous optionalUser = %v, %v", c, err)
	}
	if _, err := requireUser(anon); errCode(err) != codeUnauthenticated {
		t.Fatalf("anonymous requireUser code = %q", errCode(err))
	}

	bad := viewerForHeader(t, signer, "Bearer not-a-token")
	if _, err := optionalUser(bad); errCode(err) != codeUnauthenticated {
		t.Fatalf("invalid token must be UNAUTHENTICATED, got %q", errCode(err))
	}
	if _, err := optionalUser(viewerForHeader(t, signer, customerToken)); errCode(err) != codeUnauthenticated {
		t.Fatal("token without Bearer prefix must be rejected")
	}

	customer := viewerForHeader(t, signer, "Bearer "+customerToken)
	if c, err := requireUser(customer); err != nil || c.AccountID != "cust1" {
		t.Fatalf("customer requireUser = %+v, %v", c, err)
	}
	if _, err := requireAdmin(customer); errCode(err) != codeForbidden {
		t.Fatalf("customer requireAdmin code = %q, want FORBIDDEN", errCode(err))
	}

	admin := viewerForHeader(t, signer, "Bearer "+adminToken)
	if _, err := requireAdmin(admin); err != nil {
		t.Fatalf("admin requireAdmin err = %v", err)
	}
}

func TestCanSeeAccount(t *testing.T) {
	cust := &auth.Claims{AccountID: "a", Role: auth.RoleCustomer}
	admin := &auth.Claims{AccountID: "z", Role: auth.RoleAdmin}
	if !canSeeAccount(cust, "a") || canSeeAccount(cust, "b") || !canSeeAccount(admin, "b") || canSeeAccount(nil, "a") {
		t.Fatal("canSeeAccount rules are wrong")
	}
}
