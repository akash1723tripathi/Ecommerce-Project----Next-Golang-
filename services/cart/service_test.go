package cart

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func newTestService(t *testing.T) (Service, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rdb.Close() })
	return NewService(rdb, time.Hour), mr
}

func TestCartLifecycle(t *testing.T) {
	s, mr := newTestService(t)
	ctx := context.Background()

	c, err := s.CreateCart(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.ID) != cartIDLength {
		t.Fatalf("cart id %q has length %d", c.ID, len(c.ID))
	}
	if got, err := s.GetCart(ctx, c.ID); err != nil || len(got.Lines) != 0 {
		t.Fatalf("new cart should exist and be empty: %+v, %v", got, err)
	}

	if _, err := s.SetQuantity(ctx, c.ID, "PACE-RUNNER-9.5", 2); err != nil {
		t.Fatal(err)
	}
	got, err := s.SetQuantity(ctx, c.ID, "CITY-LOOP-8.0", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Lines) != 2 || got.Lines[0].SKU != "CITY-LOOP-8.0" || got.Lines[1].Quantity != 2 {
		t.Fatalf("lines should be sorted by sku: %+v", got.Lines)
	}

	got, _ = s.SetQuantity(ctx, c.ID, "PACE-RUNNER-9.5", 5)
	if got.Lines[1].Quantity != 5 {
		t.Fatalf("quantity should be replaced, got %+v", got.Lines)
	}
	got, _ = s.SetQuantity(ctx, c.ID, "PACE-RUNNER-9.5", 0)
	if len(got.Lines) != 1 {
		t.Fatalf("quantity 0 should remove the line: %+v", got.Lines)
	}
	// Removing the last line keeps the (empty) cart.
	if got, err = s.SetQuantity(ctx, c.ID, "CITY-LOOP-8.0", 0); err != nil || len(got.Lines) != 0 {
		t.Fatalf("empty cart should survive: %+v, %v", got, err)
	}

	if ttl := mr.TTL(key(c.ID)); ttl != time.Hour {
		t.Fatalf("ttl = %v, want 1h", ttl)
	}
	mr.FastForward(2 * time.Hour)
	if _, err := s.GetCart(ctx, c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired cart: %v", err)
	}
	if _, err := s.SetQuantity(ctx, c.ID, "CITY-LOOP-8.0", 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("writing to an expired cart must not recreate it: %v", err)
	}
}

func TestCartValidation(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	c, _ := s.CreateCart(ctx)

	for name, tc := range map[string]struct {
		sku string
		qty int32
	}{
		"lowercase sku": {"pace-runner-9.5", 1},
		"empty sku":     {"", 1},
		"negative":      {"A-9.0", -1},
		"too many":      {"A-9.0", MaxQuantity + 1},
	} {
		if _, err := s.SetQuantity(ctx, c.ID, tc.sku, tc.qty); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s: want ErrInvalidInput, got %v", name, err)
		}
	}
	for _, id := range []string{"", "short", "!!!!!!!!!!!!!!!!!!!!!!", c.ID + "x"} {
		if _, err := s.GetCart(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("GetCart(%q): want ErrNotFound, got %v", id, err)
		}
	}
}

func TestCartLineLimit(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	c, _ := s.CreateCart(ctx)
	// Checkout details live in the same hash and must not count as lines.
	email, method := "a@b.co", "standard"
	if _, err := s.SetDetails(ctx, c.ID, DetailsUpdate{Email: &email, DeliveryMethod: &method}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxLines; i++ {
		if _, err := s.SetQuantity(ctx, c.ID, fmt.Sprintf("SKU-%d", i), 1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SetQuantity(ctx, c.ID, "ONE-MORE", 1); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("line %d should be rejected: %v", MaxLines+1, err)
	}
	// Changing an existing line is still allowed when the cart is full.
	if _, err := s.SetQuantity(ctx, c.ID, "SKU-0", 3); err != nil {
		t.Fatalf("updating a line in a full cart: %v", err)
	}
}

func TestCartDetails(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	c, _ := s.CreateCart(ctx)
	email, ship, method, orderID := "a@b.co", `{"city":"Austin"}`, "standard", "order-1"
	got, err := s.SetDetails(ctx, c.ID, DetailsUpdate{Email: &email, ShippingAddress: &ship, DeliveryMethod: &method})
	if err != nil {
		t.Fatal(err)
	}
	if got.Email != email || got.ShippingAddress != ship || got.DeliveryMethod != method || got.BillingAddress != "" {
		t.Fatalf("details not stored: %+v", got.Details)
	}
	// Partial update keeps the other fields.
	got, _ = s.SetDetails(ctx, c.ID, DetailsUpdate{OrderID: &orderID})
	if got.Email != email || got.OrderID != orderID {
		t.Fatalf("partial update lost fields: %+v", got.Details)
	}
	// Changing the lines unlinks the pending order.
	got, _ = s.SetQuantity(ctx, c.ID, "A-9.0", 1)
	if got.OrderID != "" || got.Email != email {
		t.Fatalf("line change must clear only the order link: %+v", got.Details)
	}
	// Empty string clears a field; details never appear as lines.
	empty := ""
	got, _ = s.SetDetails(ctx, c.ID, DetailsUpdate{Email: &empty})
	if got.Email != "" || len(got.Lines) != 1 {
		t.Fatalf("clear failed or details leaked into lines: %+v", got)
	}
	if _, err := s.SetDetails(ctx, "AAAAAAAAAAAAAAAAAAAAAA", DetailsUpdate{Email: &email}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing cart: %v", err)
	}
}
