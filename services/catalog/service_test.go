package catalog

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeRepository struct {
	created  []Product
	filter   ListFilter
	reserved []StockLine
}

func (r *fakeRepository) Close() {}
func (r *fakeRepository) CreateProduct(_ context.Context, p Product) error {
	r.created = append(r.created, p)
	return nil
}
func (r *fakeRepository) GetProductByID(context.Context, string) (*Product, error) {
	return nil, ErrNotFound
}
func (r *fakeRepository) GetProductBySlug(context.Context, string) (*Product, error) {
	return nil, ErrNotFound
}
func (r *fakeRepository) ListProducts(_ context.Context, f ListFilter) ([]Product, error) {
	r.filter = f
	return nil, nil
}
func (r *fakeRepository) ListCategories(context.Context) ([]Category, error) { return nil, nil }
func (r *fakeRepository) ReserveStock(_ context.Context, _ string, lines []StockLine) ([]ReservedLine, error) {
	r.reserved = lines
	return nil, nil
}
func (r *fakeRepository) ReleaseStock(context.Context, string) (bool, error) { return false, nil }
func (r *fakeRepository) UpdateProduct(_ context.Context, p Product) error {
	r.created = append(r.created, p)
	return nil
}
func (r *fakeRepository) SetStock(context.Context, string, int32) (string, error) { return "p1", nil }
func (r *fakeRepository) AddVariant(context.Context, string, Variant) error       { return nil }

func validInput() NewProduct {
	return NewProduct{
		Name:       "  Pace Runner 2!  ",
		Category:   "running",
		Color:      "White",
		PriceCents: 11900,
		Variants:   []Variant{{Size: 10, Stock: 3}, {Size: 8.5, Stock: 0}},
		Images:     []Image{{URL: "https://images.example.com/pace.jpg", Alt: "Pace Runner"}},
	}
}

func TestCreateProductNormalizes(t *testing.T) {
	repo := &fakeRepository{}
	s := &catalogService{repository: repo, now: func() time.Time { return time.Unix(1700000000, 0) }}
	p, err := s.CreateProduct(context.Background(), validInput())
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Pace Runner 2!" || p.Slug != "pace-runner-2" || p.Currency != "USD" || p.ID == "" {
		t.Fatalf("unexpected product %+v", p)
	}
	if len(p.Variants) != 2 || p.Variants[0].Size != 8.5 || p.Variants[0].SKU != "PACE-RUNNER-2-8.5" || p.Variants[1].SKU != "PACE-RUNNER-2-10.0" {
		t.Fatalf("variants not sorted or SKUs wrong: %+v", p.Variants)
	}
	if !p.InStock() || len(repo.created) != 1 {
		t.Fatal("product should be stored and in stock")
	}
}

func TestCreateProductRejectsBadInput(t *testing.T) {
	cases := map[string]func(*NewProduct){
		"empty name":      func(p *NewProduct) { p.Name = " " },
		"no category":     func(p *NewProduct) { p.Category = "" },
		"zero price":      func(p *NewProduct) { p.PriceCents = 0 },
		"huge price":      func(p *NewProduct) { p.PriceCents = maxPriceCents + 1 },
		"bad slug":        func(p *NewProduct) { p.Slug = "Not A Slug" },
		"no sizes":        func(p *NewProduct) { p.Variants = nil },
		"quarter size":    func(p *NewProduct) { p.Variants = []Variant{{Size: 9.25}} },
		"duplicate size":  func(p *NewProduct) { p.Variants = []Variant{{Size: 9}, {Size: 9}} },
		"negative stock":  func(p *NewProduct) { p.Variants = []Variant{{Size: 9, Stock: -1}} },
		"http image":      func(p *NewProduct) { p.Images = []Image{{URL: "http://example.com/a.jpg"}} },
		"relative image":  func(p *NewProduct) { p.Images = []Image{{URL: "/a.jpg"}} },
		"too many images": func(p *NewProduct) { p.Images = make([]Image, maxImages+1) },
		"long name":       func(p *NewProduct) { p.Name = strings.Repeat("x", 121) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			in := validInput()
			mutate(&in)
			if _, err := NewService(&fakeRepository{}).CreateProduct(context.Background(), in); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("want ErrInvalidInput, got %v", err)
			}
		})
	}
}

func TestListProductsDefaults(t *testing.T) {
	repo := &fakeRepository{}
	s := NewService(repo)
	if _, err := s.ListProducts(context.Background(), ListFilter{IDs: []string{}, Query: "  trail ", Take: 1000}); err != nil {
		t.Fatal(err)
	}
	if repo.filter.IDs != nil || repo.filter.Take != MaxTake || repo.filter.Query != "trail" {
		t.Fatalf("filter not normalized: %+v", repo.filter)
	}
	if _, err := s.ListProducts(context.Background(), ListFilter{Query: strings.Repeat("q", 201)}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("long query: %v", err)
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"Pace Runner":       "pace-runner",
		"  City -- Loop!! ": "city-loop",
		"Air 90's":          "air-90-s",
		"Ünïcode":           "n-code",
	} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReserveStockValidatesAndSorts(t *testing.T) {
	repo := &fakeRepository{}
	s := NewService(repo)
	ctx := context.Background()
	if _, err := s.ReserveStock(ctx, "o1", []StockLine{{SKU: "B-9.0", Quantity: 1}, {SKU: " A-8.0 ", Quantity: 2}}); err != nil {
		t.Fatal(err)
	}
	if repo.reserved[0].SKU != "A-8.0" || repo.reserved[1].SKU != "B-9.0" {
		t.Fatalf("lines must be trimmed and sorted so rows lock in order: %+v", repo.reserved)
	}
	for name, lines := range map[string][]StockLine{
		"empty":     nil,
		"zero qty":  {{SKU: "A", Quantity: 0}},
		"huge qty":  {{SKU: "A", Quantity: maxLineQuantity + 1}},
		"duplicate": {{SKU: "A", Quantity: 1}, {SKU: "A", Quantity: 1}},
		"blank sku": {{SKU: " ", Quantity: 1}},
	} {
		if _, err := s.ReserveStock(ctx, "o1", lines); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s: want ErrInvalidInput, got %v", name, err)
		}
	}
	if _, err := s.ReserveStock(ctx, "", []StockLine{{SKU: "A", Quantity: 1}}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("missing order id: %v", err)
	}
}

func TestOutOfStockError(t *testing.T) {
	err := error(&OutOfStockError{SKU: "PACE-RUNNER-9.0", Available: 2})
	if !errors.Is(err, ErrOutOfStock) || err.Error() != "only 2 left of PACE-RUNNER-9.0" {
		t.Fatalf("got %v", err)
	}
	if (&OutOfStockError{SKU: "X"}).Error() != "X is sold out" {
		t.Fatal("sold out message")
	}
}

func TestAdminEditValidation(t *testing.T) {
	s := NewService(&fakeRepository{})
	ctx := context.Background()
	if _, err := s.SetStock(ctx, "A-9.0", -1); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("negative stock: %v", err)
	}
	if _, err := s.SetStock(ctx, "A-9.0", maxStock+1); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("huge stock: %v", err)
	}
	if _, err := s.AddSize(ctx, "p1", 9.25, 1); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("quarter size: %v", err)
	}
	if _, err := s.UpdateProduct(ctx, "missing", ProductUpdate{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing product: %v", err)
	}
}
