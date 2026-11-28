package graphql

import (
	"context"

	"github.com/akash1723tripathi/go-microservices/catalog"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (r *queryResolver) Products(ctx context.Context, filter *ProductFilter, pagination *PaginationInput) ([]*Product, error) {
	skip, take := bounds(pagination)
	f := catalog.ListFilter{Skip: skip, Take: take}
	if filter != nil {
		f.IDs = filter.Ids
		f.Category = deref(filter.Category)
		f.Query = deref(filter.Query)
	}
	products, err := r.server.catalogClient.ListProducts(ctx, f)
	if err != nil {
		return nil, fromGRPC(err)
	}
	result := make([]*Product, 0, len(products))
	for _, p := range products {
		result = append(result, productModel(p))
	}
	return result, nil
}

// Product returns null (not an error) for a product that does not exist, so
// the storefront can render its own 404 page.
func (r *queryResolver) Product(ctx context.Context, id *string, slug *string) (*Product, error) {
	var p *catalog.Product
	var err error
	switch {
	case id != nil && slug == nil:
		p, err = r.server.catalogClient.GetProduct(ctx, *id)
	case slug != nil && id == nil:
		p, err = r.server.catalogClient.GetProductBySlug(ctx, *slug)
	default:
		return nil, errBadInput("pass exactly one of id or slug")
	}
	if status.Code(err) == codes.NotFound {
		return nil, nil
	}
	if err != nil {
		return nil, fromGRPC(err)
	}
	return productModel(*p), nil
}

func (r *queryResolver) Categories(ctx context.Context) ([]*Category, error) {
	categories, err := r.server.catalogClient.ListCategories(ctx)
	if err != nil {
		return nil, fromGRPC(err)
	}
	result := make([]*Category, 0, len(categories))
	for _, c := range categories {
		result = append(result, &Category{Slug: c.Slug, Name: c.Name})
	}
	return result, nil
}

func (r *mutationResolver) CreateProduct(ctx context.Context, in ProductInput) (*Product, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	np := catalog.NewProduct{
		Slug:        deref(in.Slug),
		Name:        in.Name,
		Description: deref(in.Description),
		Color:       deref(in.Color),
		Category:    in.Category,
		PriceCents:  int64(in.PriceCents),
	}
	for _, v := range in.Variants {
		if v.Stock < -1<<31 || v.Stock > 1<<31-1 {
			return nil, errBadInput("stock is out of range")
		}
		np.Variants = append(np.Variants, catalog.Variant{Size: v.Size, Stock: int32(v.Stock)})
	}
	for _, img := range in.Images {
		np.Images = append(np.Images, catalog.Image{URL: img.URL, Alt: deref(img.Alt)})
	}
	ctx, cancel := context.WithTimeout(ctx, mutationTimeout)
	defer cancel()
	p, err := r.server.catalogClient.CreateProduct(ctx, np)
	if err != nil {
		return nil, fromGRPC(err)
	}
	return productModel(*p), nil
}

func productModel(p catalog.Product) *Product {
	variants := make([]*ProductVariant, 0, len(p.Variants))
	for _, v := range p.Variants {
		variants = append(variants, &ProductVariant{Sku: v.SKU, Size: v.Size, Stock: int(v.Stock), InStock: v.Stock > 0})
	}
	images := make([]*ProductImage, 0, len(p.Images))
	for _, img := range p.Images {
		images = append(images, &ProductImage{URL: img.URL, Alt: img.Alt})
	}
	return &Product{
		ID:          p.ID,
		Slug:        p.Slug,
		Name:        p.Name,
		Description: p.Description,
		Color:       p.Color,
		Category:    p.Category,
		Price:       float64(p.PriceCents) / 100,
		PriceCents:  int(p.PriceCents),
		Currency:    p.Currency,
		InStock:     p.InStock(),
		Variants:    variants,
		Images:      images,
		CreatedAt:   p.CreatedAt,
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
