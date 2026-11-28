package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func TestNewSignerRejectsShortSecret(t *testing.T) {
	if _, err := NewSigner("short"); err != ErrWeakSecret {
		t.Fatalf("err = %v, want ErrWeakSecret", err)
	}
}

func TestAccessTokenRoundTrip(t *testing.T) {
	s, _ := NewSigner(testSecret)
	tok, exp, err := s.IssueAccessToken("acc1", RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Until(exp); d < 14*time.Minute || d > AccessTokenTTL {
		t.Fatalf("unexpected expiry in %v", d)
	}
	c, err := s.ParseAccessToken(tok)
	if err != nil {
		t.Fatal(err)
	}
	if c.AccountID != "acc1" || c.Role != RoleAdmin {
		t.Fatalf("claims = %+v", c)
	}
}

func TestParseRejectsExpiredToken(t *testing.T) {
	s, _ := NewSigner(testSecret)
	s.now = func() time.Time { return time.Now().Add(-time.Hour) }
	tok, _, _ := s.IssueAccessToken("acc1", RoleCustomer)
	s.now = time.Now
	if _, err := s.ParseAccessToken(tok); err != ErrInvalidToken {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
}

func TestParseRejectsOtherSecret(t *testing.T) {
	a, _ := NewSigner(testSecret)
	b, _ := NewSigner(strings.Repeat("x", 32))
	tok, _, _ := a.IssueAccessToken("acc1", RoleCustomer)
	if _, err := b.ParseAccessToken(tok); err != ErrInvalidToken {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
}

func TestParseRejectsNoneAlgorithm(t *testing.T) {
	s, _ := NewSigner(testSecret)
	unsigned := jwt.NewWithClaims(jwt.SigningMethodNone, jwtClaims{
		Role: RoleAdmin,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: "acc1", Issuer: Issuer, Audience: jwt.ClaimStrings{Audience},
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	})
	raw, _ := unsigned.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, err := s.ParseAccessToken(raw); err != ErrInvalidToken {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
}

func TestRefreshTokenHashing(t *testing.T) {
	tok, hash, err := NewRefreshToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(tok) < 40 || HashRefreshToken(tok) != hash || hash == tok {
		t.Fatalf("token=%q hash=%q", tok, hash)
	}
	other, _, _ := NewRefreshToken()
	if other == tok {
		t.Fatal("refresh tokens must be random")
	}
}
