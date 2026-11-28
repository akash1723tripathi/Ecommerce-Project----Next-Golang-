package account

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/akash1723tripathi/go-microservices/auth"
	"github.com/segmentio/ksuid"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidInput       = errors.New("invalid input")
	ErrInvalidCredentials = errors.New("invalid email or password")
)

const (
	minPasswordLength = 8
	maxPasswordLength = 72 // bcrypt ignores bytes beyond 72
	maxNameLength     = 100
	maxEmailLength    = 254
)

type Account struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	Role      auth.Role `json:"role"`
	CreatedAt time.Time `json:"createdAt"`
}

// Session is what a successful register, login or refresh returns.
type Session struct {
	Account               Account
	AccessToken           string
	AccessTokenExpiresAt  time.Time
	RefreshToken          string
	RefreshTokenExpiresAt time.Time
}

type Service interface {
	Register(ctx context.Context, name, email, password string) (*Session, error)
	Login(ctx context.Context, email, password string) (*Session, error)
	Refresh(ctx context.Context, refreshToken string) (*Session, error)
	Logout(ctx context.Context, refreshToken string) error
	GetAccount(ctx context.Context, id string) (*Account, error)
	GetAccounts(ctx context.Context, skip uint64, take uint64) ([]Account, error)
}

type accountService struct {
	repository  Repository
	signer      *auth.Signer
	adminEmails map[string]bool
	bcryptCost  int
	// dummyHash is compared against when an email is unknown, so a failed login
	// takes about as long whether or not the account exists.
	dummyHash []byte
	now       func() time.Time
}

// NewService builds the account service. Emails in adminEmails get the admin role
// when they register.
func NewService(repository Repository, signer *auth.Signer, adminEmails []string) Service {
	return newService(repository, signer, adminEmails, bcrypt.DefaultCost)
}

func newService(repository Repository, signer *auth.Signer, adminEmails []string, cost int) *accountService {
	admins := make(map[string]bool, len(adminEmails))
	for _, e := range adminEmails {
		if e = normalizeEmail(e); e != "" {
			admins[e] = true
		}
	}
	random := make([]byte, 16)
	_, _ = rand.Read(random)
	dummy, _ := bcrypt.GenerateFromPassword([]byte(hex.EncodeToString(random)), cost)
	return &accountService{
		repository:  repository,
		signer:      signer,
		adminEmails: admins,
		bcryptCost:  cost,
		dummyHash:   dummy,
		now:         time.Now,
	}
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func validateEmail(email string) error {
	if email == "" || len(email) > maxEmailLength {
		return fmt.Errorf("%w: email is required", ErrInvalidInput)
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return fmt.Errorf("%w: email is not valid", ErrInvalidInput)
	}
	return nil
}

func (s *accountService) Register(ctx context.Context, name, email, password string) (*Session, error) {
	name = strings.TrimSpace(name)
	email = normalizeEmail(email)
	if name == "" || utf8.RuneCountInString(name) > maxNameLength {
		return nil, fmt.Errorf("%w: name must be 1-%d characters", ErrInvalidInput, maxNameLength)
	}
	if err := validateEmail(email); err != nil {
		return nil, err
	}
	if len(password) < minPasswordLength || len(password) > maxPasswordLength {
		return nil, fmt.Errorf("%w: password must be %d-%d characters", ErrInvalidInput, minPasswordLength, maxPasswordLength)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.bcryptCost)
	if err != nil {
		return nil, err
	}
	role := auth.RoleCustomer
	if s.adminEmails[email] {
		role = auth.RoleAdmin
	}
	account := Account{
		ID:        ksuid.New().String(),
		Name:      name,
		Email:     email,
		Role:      role,
		CreatedAt: s.now().UTC(),
	}
	if err := s.repository.CreateAccount(ctx, account, string(hash)); err != nil {
		return nil, err
	}
	return s.startSession(ctx, account)
}

func (s *accountService) Login(ctx context.Context, email, password string) (*Session, error) {
	account, hash, err := s.repository.GetCredentialsByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, ErrNotFound) || (err == nil && hash == "") {
		_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return nil, ErrInvalidCredentials
	}
	return s.startSession(ctx, *account)
}

func (s *accountService) Refresh(ctx context.Context, refreshToken string) (*Session, error) {
	if refreshToken == "" {
		return nil, ErrRefreshTokenUnknown
	}
	newToken, newHash, err := auth.NewRefreshToken()
	if err != nil {
		return nil, err
	}
	now := s.now()
	expiresAt := now.Add(auth.RefreshTokenTTL)
	accountID, err := s.repository.RotateRefreshToken(ctx, auth.HashRefreshToken(refreshToken), newHash, expiresAt, now)
	if err != nil {
		return nil, err
	}
	account, err := s.repository.GetAccountByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	access, accessExp, err := s.signer.IssueAccessToken(account.ID, account.Role)
	if err != nil {
		return nil, err
	}
	return &Session{
		Account:               *account,
		AccessToken:           access,
		AccessTokenExpiresAt:  accessExp,
		RefreshToken:          newToken,
		RefreshTokenExpiresAt: expiresAt,
	}, nil
}

func (s *accountService) Logout(ctx context.Context, refreshToken string) error {
	if refreshToken == "" {
		return nil
	}
	return s.repository.RevokeRefreshToken(ctx, auth.HashRefreshToken(refreshToken), s.now())
}

func (s *accountService) startSession(ctx context.Context, account Account) (*Session, error) {
	access, accessExp, err := s.signer.IssueAccessToken(account.ID, account.Role)
	if err != nil {
		return nil, err
	}
	refresh, refreshHash, err := auth.NewRefreshToken()
	if err != nil {
		return nil, err
	}
	refreshExp := s.now().Add(auth.RefreshTokenTTL)
	if err := s.repository.SaveRefreshToken(ctx, refreshHash, account.ID, refreshExp); err != nil {
		return nil, err
	}
	return &Session{
		Account:               account,
		AccessToken:           access,
		AccessTokenExpiresAt:  accessExp,
		RefreshToken:          refresh,
		RefreshTokenExpiresAt: refreshExp,
	}, nil
}

func (s *accountService) GetAccount(ctx context.Context, id string) (*Account, error) {
	if id == "" {
		return nil, fmt.Errorf("%w: id is required", ErrInvalidInput)
	}
	return s.repository.GetAccountByID(ctx, id)
}

func (s *accountService) GetAccounts(ctx context.Context, skip uint64, take uint64) ([]Account, error) {
	if take == 0 || take > 100 {
		take = 100
	}
	return s.repository.ListAccounts(ctx, skip, take)
}
