package account

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/akash1723tripathi/go-microservices/auth"
	"golang.org/x/crypto/bcrypt"
)

type storedToken struct {
	accountID  string
	expiresAt  time.Time
	revoked    bool
	replacedAt time.Time
}

// memoryRepository mirrors the Postgres repository's rules in memory.
type memoryRepository struct {
	mu       sync.Mutex
	accounts map[string]Account
	hashes   map[string]string // account ID -> password hash
	tokens   map[string]*storedToken
}

func newMemoryRepository() *memoryRepository {
	return &memoryRepository{accounts: map[string]Account{}, hashes: map[string]string{}, tokens: map[string]*storedToken{}}
}

func (m *memoryRepository) Close() {}

func (m *memoryRepository) CreateAccount(_ context.Context, a Account, hash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.accounts {
		if existing.Email == a.Email {
			return ErrEmailTaken
		}
	}
	m.accounts[a.ID] = a
	m.hashes[a.ID] = hash
	return nil
}

func (m *memoryRepository) GetAccountByID(_ context.Context, id string) (*Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.accounts[id]
	if !ok {
		return nil, ErrNotFound
	}
	return &a, nil
}

func (m *memoryRepository) GetCredentialsByEmail(_ context.Context, email string) (*Account, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.accounts {
		if a.Email == email {
			return &a, m.hashes[a.ID], nil
		}
	}
	return nil, "", ErrNotFound
}

func (m *memoryRepository) ListAccounts(context.Context, uint64, uint64) ([]Account, error) {
	return nil, nil
}

func (m *memoryRepository) SaveRefreshToken(_ context.Context, hash, accountID string, exp time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokens[hash] = &storedToken{accountID: accountID, expiresAt: exp}
	return nil
}

func (m *memoryRepository) RotateRefreshToken(_ context.Context, oldHash, newHash string, exp, now time.Time) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tokens[oldHash]
	if !ok {
		return "", ErrRefreshTokenUnknown
	}
	inGrace := !t.replacedAt.IsZero() && now.Sub(t.replacedAt) <= RefreshReuseGrace
	if t.revoked && !inGrace {
		for _, other := range m.tokens {
			if other.accountID == t.accountID {
				other.revoked = true
			}
		}
		return "", ErrRefreshTokenReused
	}
	if !t.expiresAt.After(now) {
		return "", ErrRefreshTokenUnknown
	}
	if !inGrace {
		t.revoked, t.replacedAt = true, now
	}
	m.tokens[newHash] = &storedToken{accountID: t.accountID, expiresAt: exp}
	return t.accountID, nil
}

func (m *memoryRepository) RevokeRefreshToken(_ context.Context, hash string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.tokens[hash]; ok {
		t.revoked = true
	}
	return nil
}

func newTestService(t *testing.T, admins ...string) (*accountService, *memoryRepository) {
	t.Helper()
	signer, err := auth.NewSigner("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	repo := newMemoryRepository()
	return newService(repo, signer, admins, bcrypt.MinCost), repo
}

var ctx = context.Background()

func TestRegisterCreatesCustomerAndSession(t *testing.T) {
	s, repo := newTestService(t)
	session, err := s.Register(ctx, "  Asha  ", " Asha@Example.COM ", "correct-horse")
	if err != nil {
		t.Fatal(err)
	}
	a := session.Account
	if a.Name != "Asha" || a.Email != "asha@example.com" || a.Role != auth.RoleCustomer {
		t.Fatalf("account = %+v", a)
	}
	if repo.hashes[a.ID] == "correct-horse" || bcrypt.CompareHashAndPassword([]byte(repo.hashes[a.ID]), []byte("correct-horse")) != nil {
		t.Fatal("password must be stored as a bcrypt hash")
	}
	claims, err := s.signer.ParseAccessToken(session.AccessToken)
	if err != nil || claims.AccountID != a.ID {
		t.Fatalf("access token invalid: %v %+v", err, claims)
	}
	if _, ok := repo.tokens[auth.HashRefreshToken(session.RefreshToken)]; !ok {
		t.Fatal("refresh token hash was not stored")
	}
}

func TestRegisterGivesAdminRoleToConfiguredEmails(t *testing.T) {
	s, _ := newTestService(t, "Owner@Stride.dev")
	session, err := s.Register(ctx, "Owner", "owner@stride.dev", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if session.Account.Role != auth.RoleAdmin {
		t.Fatalf("role = %q, want admin", session.Account.Role)
	}
}

func TestRegisterValidatesInput(t *testing.T) {
	s, _ := newTestService(t)
	cases := []struct{ name, email, password string }{
		{"", "a@b.co", "password123"},
		{"A", "not-an-email", "password123"},
		{"A", "Asha <a@b.co>", "password123"},
		{"A", "a@b.co", "short"},
		{"A", "a@b.co", string(make([]byte, 73))},
	}
	for _, c := range cases {
		if _, err := s.Register(ctx, c.name, c.email, c.password); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("Register(%q, %q, len %d) err = %v, want ErrInvalidInput", c.name, c.email, len(c.password), err)
		}
	}
}

func TestRegisterRejectsDuplicateEmail(t *testing.T) {
	s, _ := newTestService(t)
	if _, err := s.Register(ctx, "A", "a@b.co", "password123"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Register(ctx, "B", "A@B.CO", "password456"); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("err = %v, want ErrEmailTaken", err)
	}
}

func TestLogin(t *testing.T) {
	s, _ := newTestService(t)
	if _, err := s.Register(ctx, "A", "a@b.co", "password123"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Login(ctx, "A@B.co", "password123"); err != nil {
		t.Fatalf("valid login failed: %v", err)
	}
	if _, err := s.Login(ctx, "a@b.co", "wrong-password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password err = %v", err)
	}
	if _, err := s.Login(ctx, "nobody@b.co", "password123"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unknown email err = %v", err)
	}
}

func TestRefreshRotatesAndDetectsReuse(t *testing.T) {
	s, _ := newTestService(t)
	first, err := s.Register(ctx, "A", "a@b.co", "password123")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Refresh(ctx, first.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if second.RefreshToken == first.RefreshToken {
		t.Fatal("refresh must issue a new refresh token")
	}
	// After the grace window, presenting the rotated token again revokes every
	// session of the account...
	later := time.Now().Add(RefreshReuseGrace + time.Second)
	s.now = func() time.Time { return later }
	if _, err := s.Refresh(ctx, first.RefreshToken); !errors.Is(err, ErrRefreshTokenReused) {
		t.Fatalf("reuse err = %v, want ErrRefreshTokenReused", err)
	}
	// ...including the newest one.
	if _, err := s.Refresh(ctx, second.RefreshToken); !errors.Is(err, ErrRefreshTokenReused) {
		t.Fatalf("after reuse err = %v, want ErrRefreshTokenReused", err)
	}
}

func TestRefreshGraceAllowsParallelRefresh(t *testing.T) {
	s, _ := newTestService(t)
	first, _ := s.Register(ctx, "A", "a@b.co", "password123")
	start := time.Now()
	s.now = func() time.Time { return start }
	a, err := s.Refresh(ctx, first.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	// A second request racing with the same (just rotated) token, 2s later.
	s.now = func() time.Time { return start.Add(2 * time.Second) }
	b, err := s.Refresh(ctx, first.RefreshToken)
	if err != nil {
		t.Fatalf("parallel refresh inside the grace window must succeed: %v", err)
	}
	if _, err := s.Refresh(ctx, a.RefreshToken); err != nil {
		t.Fatalf("first branch must stay valid: %v", err)
	}
	if _, err := s.Refresh(ctx, b.RefreshToken); err != nil {
		t.Fatalf("second branch must stay valid: %v", err)
	}
}

func TestRefreshAfterLogoutHasNoGrace(t *testing.T) {
	s, _ := newTestService(t)
	session, _ := s.Register(ctx, "A", "a@b.co", "password123")
	if err := s.Logout(ctx, session.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Refresh(ctx, session.RefreshToken); err == nil {
		t.Fatal("a signed-out token must never get a grace window")
	}
}

func TestRefreshRejectsExpiredToken(t *testing.T) {
	s, _ := newTestService(t)
	session, _ := s.Register(ctx, "A", "a@b.co", "password123")
	s.now = func() time.Time { return time.Now().Add(auth.RefreshTokenTTL + time.Hour) }
	if _, err := s.Refresh(ctx, session.RefreshToken); !errors.Is(err, ErrRefreshTokenUnknown) {
		t.Fatalf("err = %v, want ErrRefreshTokenUnknown", err)
	}
}

func TestLogoutRevokesRefreshToken(t *testing.T) {
	s, _ := newTestService(t)
	session, _ := s.Register(ctx, "A", "a@b.co", "password123")
	if err := s.Logout(ctx, session.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Refresh(ctx, session.RefreshToken); err == nil {
		t.Fatal("refresh after logout must fail")
	}
}
