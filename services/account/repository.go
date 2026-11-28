package account

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/akash1723tripathi/go-microservices/auth"
	"github.com/lib/pq"
)

// RefreshReuseGrace is how long a just-rotated refresh token may still be
// exchanged, so parallel requests that refresh at the same moment do not
// trip reuse detection. Real theft is still caught after the window.
const RefreshReuseGrace = 30 * time.Second

var (
	ErrNotFound   = errors.New("account not found")
	ErrEmailTaken = errors.New("an account with this email already exists")
	// ErrRefreshTokenUnknown covers missing, expired and revoked refresh tokens.
	ErrRefreshTokenUnknown = errors.New("refresh token is not valid")
	// ErrRefreshTokenReused means a revoked token was presented again: every
	// session of that account has been revoked as a precaution.
	ErrRefreshTokenReused = errors.New("refresh token was already used")
)

type Repository interface {
	Close()
	CreateAccount(ctx context.Context, account Account, passwordHash string) error
	GetAccountByID(ctx context.Context, id string) (*Account, error)
	// GetCredentialsByEmail returns the account and its password hash ("" when the
	// account has no password, e.g. Google-only).
	GetCredentialsByEmail(ctx context.Context, email string) (*Account, string, error)
	ListAccounts(ctx context.Context, skip uint64, take uint64) ([]Account, error)

	SaveRefreshToken(ctx context.Context, hash, accountID string, expiresAt time.Time) error
	// RotateRefreshToken revokes oldHash and stores newHash for the same account,
	// returning the account ID.
	RotateRefreshToken(ctx context.Context, oldHash, newHash string, newExpiresAt, now time.Time) (string, error)
	RevokeRefreshToken(ctx context.Context, hash string, now time.Time) error
}

type postgresRepository struct {
	db *sql.DB
}

func NewPostgresRepository(url string) (Repository, error) {
	db, err := sql.Open("postgres", url)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return &postgresRepository{db}, nil
}

func (r *postgresRepository) Close() {
	r.db.Close()
}

const accountColumns = "id, name, email, role, created_at"

func scanAccount(row interface{ Scan(...any) error }, a *Account, extra ...any) error {
	var role string
	dest := append([]any{&a.ID, &a.Name, &a.Email, &role, &a.CreatedAt}, extra...)
	if err := row.Scan(dest...); err != nil {
		return err
	}
	a.Role = auth.Role(role)
	return nil
}

func (r *postgresRepository) CreateAccount(ctx context.Context, a Account, passwordHash string) error {
	_, err := r.db.ExecContext(ctx,
		"INSERT INTO accounts(id, name, email, password_hash, role, created_at) VALUES ($1, $2, $3, $4, $5, $6)",
		a.ID, a.Name, a.Email, passwordHash, string(a.Role), a.CreatedAt)
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" { // unique_violation
		return ErrEmailTaken
	}
	return err
}

func (r *postgresRepository) GetAccountByID(ctx context.Context, id string) (*Account, error) {
	a := &Account{}
	err := scanAccount(r.db.QueryRowContext(ctx, "SELECT "+accountColumns+" FROM accounts WHERE id = $1", id), a)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return a, nil
}

func (r *postgresRepository) GetCredentialsByEmail(ctx context.Context, email string) (*Account, string, error) {
	a := &Account{}
	var hash sql.NullString
	err := scanAccount(r.db.QueryRowContext(ctx,
		"SELECT "+accountColumns+", password_hash FROM accounts WHERE email = $1", email), a, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	return a, hash.String, nil
}

func (r *postgresRepository) ListAccounts(ctx context.Context, skip uint64, take uint64) ([]Account, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+accountColumns+" FROM accounts ORDER BY created_at DESC, id DESC OFFSET $1 LIMIT $2", skip, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	accounts := make([]Account, 0)
	for rows.Next() {
		var a Account
		if err := scanAccount(rows, &a); err != nil {
			return nil, err
		}
		accounts = append(accounts, a)
	}
	return accounts, rows.Err()
}

func (r *postgresRepository) SaveRefreshToken(ctx context.Context, hash, accountID string, expiresAt time.Time) error {
	_, err := r.db.ExecContext(ctx,
		"INSERT INTO refresh_tokens(token_hash, account_id, expires_at) VALUES ($1, $2, $3)", hash, accountID, expiresAt)
	return err
}

func (r *postgresRepository) RotateRefreshToken(ctx context.Context, oldHash, newHash string, newExpiresAt, now time.Time) (string, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	var accountID string
	var expiresAt time.Time
	var revokedAt, replacedAt sql.NullTime
	err = tx.QueryRowContext(ctx,
		"SELECT account_id, expires_at, revoked_at, replaced_at FROM refresh_tokens WHERE token_hash = $1 FOR UPDATE", oldHash).
		Scan(&accountID, &expiresAt, &revokedAt, &replacedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrRefreshTokenUnknown
	}
	if err != nil {
		return "", err
	}

	// A token rotated moments ago is being used again by a parallel request
	// from the same browser (two tabs, or a page and its prefetches racing to
	// refresh). Within the grace window that is not theft: issue another pair.
	inGrace := replacedAt.Valid && now.Sub(replacedAt.Time) <= RefreshReuseGrace
	if revokedAt.Valid && !inGrace {
		// Reuse of a rotated or signed-out token: treat it as stolen and end every session.
		if _, err := tx.ExecContext(ctx,
			"UPDATE refresh_tokens SET revoked_at = $2 WHERE account_id = $1 AND revoked_at IS NULL", accountID, now); err != nil {
			return "", err
		}
		if err := tx.Commit(); err != nil {
			return "", err
		}
		return "", ErrRefreshTokenReused
	}
	if !expiresAt.After(now) {
		return "", ErrRefreshTokenUnknown
	}

	if !inGrace {
		if _, err := tx.ExecContext(ctx,
			"UPDATE refresh_tokens SET revoked_at = $2, replaced_at = $2 WHERE token_hash = $1", oldHash, now); err != nil {
			return "", err
		}
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO refresh_tokens(token_hash, account_id, expires_at) VALUES ($1, $2, $3)", newHash, accountID, newExpiresAt); err != nil {
		return "", err
	}
	return accountID, tx.Commit()
}

func (r *postgresRepository) RevokeRefreshToken(ctx context.Context, hash string, now time.Time) error {
	_, err := r.db.ExecContext(ctx,
		"UPDATE refresh_tokens SET revoked_at = $2 WHERE token_hash = $1 AND revoked_at IS NULL", hash, now)
	return err
}
