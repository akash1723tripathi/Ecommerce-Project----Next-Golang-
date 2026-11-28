// Package auth holds the token rules shared by the account service (which issues
// tokens) and the GraphQL gateway (which verifies them).
//
// Access tokens are short-lived HS256 JWTs signed with a shared secret
// (JWT_SECRET). Refresh tokens are opaque random strings; services store only
// their SHA-256 hash, so a database leak does not leak usable tokens.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	Issuer   = "stride-account"
	Audience = "stride"

	AccessTokenTTL  = 15 * time.Minute
	RefreshTokenTTL = 30 * 24 * time.Hour

	// MinSecretLength guards against weak HS256 keys.
	MinSecretLength = 32
)

// Role is an account's permission level.
type Role string

const (
	RoleCustomer Role = "customer"
	RoleAdmin    Role = "admin"
)

func (r Role) Valid() bool { return r == RoleCustomer || r == RoleAdmin }

var (
	ErrWeakSecret   = fmt.Errorf("JWT secret must be at least %d characters", MinSecretLength)
	ErrInvalidToken = errors.New("invalid or expired token")
)

// Claims are the fields carried in an access token.
type Claims struct {
	AccountID string
	Role      Role
}

type jwtClaims struct {
	Role Role `json:"role"`
	jwt.RegisteredClaims
}

// Signer issues and verifies access tokens.
type Signer struct {
	secret []byte
	now    func() time.Time
}

func NewSigner(secret string) (*Signer, error) {
	if len(secret) < MinSecretLength {
		return nil, ErrWeakSecret
	}
	return &Signer{secret: []byte(secret), now: time.Now}, nil
}

// IssueAccessToken returns a signed JWT and its expiry time.
func (s *Signer) IssueAccessToken(accountID string, role Role) (string, time.Time, error) {
	now := s.now()
	expiresAt := now.Add(AccessTokenTTL)
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwtClaims{
		Role: role,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   accountID,
			Issuer:    Issuer,
			Audience:  jwt.ClaimStrings{Audience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	})
	signed, err := token.SignedString(s.secret)
	if err != nil {
		return "", time.Time{}, err
	}
	return signed, expiresAt, nil
}

// ParseAccessToken verifies the signature, algorithm, issuer, audience and expiry.
func (s *Signer) ParseAccessToken(raw string) (*Claims, error) {
	var c jwtClaims
	_, err := jwt.ParseWithClaims(raw, &c, func(*jwt.Token) (any, error) { return s.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(Issuer),
		jwt.WithAudience(Audience),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(s.now),
	)
	if err != nil || c.Subject == "" || !c.Role.Valid() {
		return nil, ErrInvalidToken
	}
	return &Claims{AccountID: c.Subject, Role: c.Role}, nil
}

// NewRefreshToken returns a random token for the client and the hash to store.
func NewRefreshToken() (token string, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashRefreshToken(token), nil
}

// HashRefreshToken is the value stored and looked up in the database.
func HashRefreshToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
