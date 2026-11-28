package catalog

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/segmentio/ksuid"
)

var (
	ErrInvalidInput    = errors.New("invalid input")
	ErrNotFound        = errors.New("product not found")
	ErrSlugTaken       = errors.New("a product with this slug already exists")
	ErrUnknownCategory = errors.New("unknown category")
)

// Limits on what a product may contain.
const (
	MaxTake         = 100
	maxIDs          = 100
	maxVariants     = 30
	maxImages       = 10
	maxPriceCents   = 1_000_000 // $10,000
	maxStock        = 100_000
	maxQueryLength  = 200
	DefaultCurrency = "USD"
)

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

type Category struct {
	Slug string
	Name string
}

// Variant is one size of a product, with its own stock.
type Variant struct {
	SKU   string
	Size  float64 // US size, in half steps
	Stock int32
}

type Image struct {
	URL string
	Alt string
}

type Product struct {
	ID          string
	Slug        string
	Name        string
	Description string
	Color       string
	Category    string
	PriceCents  int64
	Currency    string
	Variants    []Variant
	Images      []Image
	CreatedAt   time.Time
}

// InStock reports whether at least one size can be bought.
func (p Product) InStock() bool {
	for _, v := range p.Variants {
		if v.Stock > 0 {
			return true
		}
	}
	return false
}

// NewProduct is the input for CreateProduct. Slug is derived from Name when
// empty; variant SKUs are always generated.
type NewProduct struct {
	Slug        string
	Name        string
	Description string
	Color       string
	Category    string
	PriceCents  int64
	Variants    []Variant
	Images      []Image
}

// ListFilter narrows ListProducts. All fields are optional and combine with AND.
type ListFilter struct {
	IDs      []string
	SKUs     []string // products that have any of these sizes
	Category string
	Query    string // full-text search over name, color and description
	Skip     uint64
	Take     uint64
}

type Service interface {
	CreateProduct(ctx context.Context, in NewProduct) (*Product, error)
	GetProduct(ctx context.Context, id string) (*Product, error)
	GetProductBySlug(ctx context.Context, slug string) (*Product, error)
	ListProducts(ctx context.Context, f ListFilter) ([]Product, error)
	ListCategories(ctx context.Context) ([]Category, error)
	ReserveStock(ctx context.Context, orderID string, lines []StockLine) ([]ReservedLine, error)
	ReleaseStock(ctx context.Context, orderID string) (bool, error)
	UpdateProduct(ctx context.Context, id string, u ProductUpdate) (*Product, error)
	SetStock(ctx context.Context, sku string, stock int32) (*Product, error)
	AddSize(ctx context.Context, productID string, size float64, stock int32) (*Product, error)
}

type catalogService struct {
	repository Repository
	now        func() time.Time
}

func NewService(r Repository) Service {
	return &catalogService{repository: r, now: time.Now}
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidInput, fmt.Sprintf(format, args...))
}

func (s *catalogService) CreateProduct(ctx context.Context, in NewProduct) (*Product, error) {
	p, err := validateNewProduct(in)
	if err != nil {
		return nil, err
	}
	p.ID = ksuid.New().String()
	p.CreatedAt = s.now().UTC().Truncate(time.Microsecond)
	if err := s.repository.CreateProduct(ctx, *p); err != nil {
		return nil, err
	}
	return p, nil
}

func validateNewProduct(in NewProduct) (*Product, error) {
	p := &Product{
		Name:        strings.TrimSpace(in.Name),
		Description: strings.TrimSpace(in.Description),
		Color:       strings.TrimSpace(in.Color),
		Category:    strings.TrimSpace(in.Category),
		PriceCents:  in.PriceCents,
		Currency:    DefaultCurrency,
	}
	if n := utf8.RuneCountInString(p.Name); n == 0 || n > 120 {
		return nil, invalid("name must be 1-120 characters")
	}
	if utf8.RuneCountInString(p.Description) > 5000 {
		return nil, invalid("description must be at most 5000 characters")
	}
	if utf8.RuneCountInString(p.Color) > 60 {
		return nil, invalid("color must be at most 60 characters")
	}
	if !slugPattern.MatchString(p.Category) {
		return nil, invalid("category is required")
	}
	if p.PriceCents <= 0 || p.PriceCents > maxPriceCents {
		return nil, invalid("price must be between 0.01 and 10000.00")
	}

	p.Slug = strings.TrimSpace(in.Slug)
	if p.Slug == "" {
		p.Slug = Slugify(p.Name)
	}
	if len(p.Slug) > 80 || !slugPattern.MatchString(p.Slug) {
		return nil, invalid("slug must be lowercase letters, digits and single hyphens (max 80)")
	}

	if len(in.Variants) == 0 || len(in.Variants) > maxVariants {
		return nil, invalid("a product needs 1-%d sizes", maxVariants)
	}
	seen := make(map[float64]bool, len(in.Variants))
	for _, v := range in.Variants {
		// Sizes are US sizes in half steps: 1, 1.5, ... 20.
		if v.Size < 1 || v.Size > 20 || v.Size*2 != math.Trunc(v.Size*2) {
			return nil, invalid("size %v must be between 1 and 20 in half steps", v.Size)
		}
		if seen[v.Size] {
			return nil, invalid("size %v is listed twice", v.Size)
		}
		seen[v.Size] = true
		if v.Stock < 0 || v.Stock > maxStock {
			return nil, invalid("stock must be between 0 and %d", maxStock)
		}
		p.Variants = append(p.Variants, Variant{SKU: SKU(p.Slug, v.Size), Size: v.Size, Stock: v.Stock})
	}
	sort.Slice(p.Variants, func(i, j int) bool { return p.Variants[i].Size < p.Variants[j].Size })

	if len(in.Images) > maxImages {
		return nil, invalid("at most %d images", maxImages)
	}
	for _, img := range in.Images {
		u, err := url.Parse(strings.TrimSpace(img.URL))
		if err != nil || u.Scheme != "https" || u.Host == "" || len(img.URL) > 2048 {
			return nil, invalid("image URLs must be absolute https URLs")
		}
		alt := strings.TrimSpace(img.Alt)
		if utf8.RuneCountInString(alt) > 200 {
			return nil, invalid("image alt text must be at most 200 characters")
		}
		p.Images = append(p.Images, Image{URL: u.String(), Alt: alt})
	}
	return p, nil
}

// Slugify turns "Pace Runner 2!" into "pace-runner-2".
func Slugify(s string) string {
	var b strings.Builder
	hyphen := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			hyphen = false
		case b.Len() > 0 && !hyphen:
			b.WriteByte('-')
			hyphen = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

// SKU builds a stable stock-keeping unit, e.g. "PACE-RUNNER-9.5".
func SKU(slug string, size float64) string {
	return strings.ToUpper(slug) + "-" + strconv.FormatFloat(size, 'f', 1, 64)
}

func (s *catalogService) GetProduct(ctx context.Context, id string) (*Product, error) {
	if id == "" {
		return nil, invalid("id is required")
	}
	return s.repository.GetProductByID(ctx, id)
}

func (s *catalogService) GetProductBySlug(ctx context.Context, slug string) (*Product, error) {
	if !slugPattern.MatchString(slug) {
		return nil, ErrNotFound
	}
	return s.repository.GetProductBySlug(ctx, slug)
}

func (s *catalogService) ListProducts(ctx context.Context, f ListFilter) ([]Product, error) {
	f.Query = strings.TrimSpace(f.Query)
	f.Category = strings.TrimSpace(f.Category)
	if utf8.RuneCountInString(f.Query) > maxQueryLength {
		return nil, invalid("search query must be at most %d characters", maxQueryLength)
	}
	if len(f.IDs) > maxIDs || len(f.SKUs) > maxIDs {
		return nil, invalid("at most %d ids or skus", maxIDs)
	}
	if len(f.IDs) == 0 {
		f.IDs = nil // no ID filter
	}
	if len(f.SKUs) == 0 {
		f.SKUs = nil
	}
	if f.Take == 0 || f.Take > MaxTake {
		f.Take = MaxTake
	}
	return s.repository.ListProducts(ctx, f)
}

func (s *catalogService) ListCategories(ctx context.Context) ([]Category, error) {
	return s.repository.ListCategories(ctx)
}
