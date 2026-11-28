// Package cart stores shopping carts in Redis. A cart is a hash of
// size SKU -> quantity that expires after a period of inactivity. The cart ID
// is a random, unguessable token: whoever holds it can use the cart, like a
// session cookie.
package cart

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

var (
	ErrInvalidInput = errors.New("invalid input")
	ErrNotFound     = errors.New("cart not found or expired")
)

const (
	MaxLines      = 50 // distinct sizes per cart
	MaxQuantity   = 10 // pairs of one size
	DefaultTTL    = 30 * 24 * time.Hour
	keyPrefix     = "cart:"
	skuField      = "sku:"
	createdField  = "_created" // keeps the hash alive while the cart is empty
	cartIDBytes   = 16
	cartIDLength  = 22 // base64url of 16 bytes, no padding
	maxSKULength  = 100
	lineFullError = -2
	missingError  = -1
)

var skuPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9.-]*$`)

type Line struct {
	SKU      string
	Quantity int32
}

type Cart struct {
	ID    string
	Lines []Line // sorted by SKU
}

type Service interface {
	CreateCart(ctx context.Context) (*Cart, error)
	GetCart(ctx context.Context, id string) (*Cart, error)
	// SetQuantity sets a size's quantity; 0 removes it from the cart.
	SetQuantity(ctx context.Context, id, sku string, quantity int32) (*Cart, error)
	DeleteCart(ctx context.Context, id string) error
}

type redisService struct {
	rdb *redis.Client
	ttl time.Duration
	now func() time.Time
}

func NewService(rdb *redis.Client, ttl time.Duration) Service {
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	return &redisService{rdb: rdb, ttl: ttl, now: time.Now}
}

func key(id string) string { return keyPrefix + id }

func validID(id string) bool {
	if len(id) != cartIDLength {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(id)
	return err == nil
}

func (s *redisService) CreateCart(ctx context.Context) (*Cart, error) {
	b := make([]byte, cartIDBytes)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	id := base64.RawURLEncoding.EncodeToString(b)
	_, err := s.rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.HSet(ctx, key(id), createdField, s.now().Unix())
		p.Expire(ctx, key(id), s.ttl)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &Cart{ID: id, Lines: []Line{}}, nil
}

func (s *redisService) GetCart(ctx context.Context, id string) (*Cart, error) {
	if !validID(id) {
		return nil, ErrNotFound
	}
	fields, err := s.rdb.HGetAll(ctx, key(id)).Result()
	if err != nil {
		return nil, err
	}
	if len(fields) == 0 {
		return nil, ErrNotFound
	}
	// Reading a cart counts as activity.
	s.rdb.Expire(ctx, key(id), s.ttl)

	c := &Cart{ID: id, Lines: []Line{}}
	for f, v := range fields {
		sku, ok := strings.CutPrefix(f, skuField)
		if !ok {
			continue
		}
		q, err := strconv.ParseInt(v, 10, 32)
		if err != nil || q <= 0 {
			continue
		}
		c.Lines = append(c.Lines, Line{SKU: sku, Quantity: int32(q)})
	}
	sort.Slice(c.Lines, func(i, j int) bool { return c.Lines[i].SKU < c.Lines[j].SKU })
	return c, nil
}

// setQuantity runs atomically in Redis, so two tabs editing the same cart
// cannot push it past MaxLines.
var setQuantity = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 0 then return -1 end
local field = ARGV[1]
local qty = tonumber(ARGV[2])
if qty == 0 then
  redis.call('HDEL', KEYS[1], field)
else
  if redis.call('HEXISTS', KEYS[1], field) == 0 and (redis.call('HLEN', KEYS[1]) - 1) >= tonumber(ARGV[3]) then
    return -2
  end
  redis.call('HSET', KEYS[1], field, qty)
end
redis.call('EXPIRE', KEYS[1], ARGV[4])
return 0
`)

func (s *redisService) SetQuantity(ctx context.Context, id, sku string, quantity int32) (*Cart, error) {
	if !validID(id) {
		return nil, ErrNotFound
	}
	sku = strings.TrimSpace(sku)
	if len(sku) > maxSKULength || !skuPattern.MatchString(sku) {
		return nil, fmt.Errorf("%w: invalid sku", ErrInvalidInput)
	}
	if quantity < 0 || quantity > MaxQuantity {
		return nil, fmt.Errorf("%w: quantity must be between 0 and %d", ErrInvalidInput, MaxQuantity)
	}
	res, err := setQuantity.Run(ctx, s.rdb, []string{key(id)},
		skuField+sku, quantity, MaxLines, int64(s.ttl/time.Second)).Int()
	if err != nil {
		return nil, err
	}
	switch res {
	case missingError:
		return nil, ErrNotFound
	case lineFullError:
		return nil, fmt.Errorf("%w: a cart holds at most %d different sizes", ErrInvalidInput, MaxLines)
	}
	return s.GetCart(ctx, id)
}

func (s *redisService) DeleteCart(ctx context.Context, id string) error {
	if !validID(id) {
		return nil
	}
	return s.rdb.Del(ctx, key(id)).Err()
}
