package catalog

import (
	"context"
	"errors"
	"math"

	"github.com/lib/pq"
)

// ProductUpdate changes only the fields that are set. Images, when set,
// replace the whole list. The slug and the SKUs never change, so links and
// order history keep working.
type ProductUpdate struct {
	Name        *string
	Description *string
	Color       *string
	Category    *string
	PriceCents  *int64
	Images      *[]Image
}

var ErrSizeExists = errors.New("this product already has that size")

func (s *catalogService) UpdateProduct(ctx context.Context, id string, u ProductUpdate) (*Product, error) {
	current, err := s.GetProduct(ctx, id)
	if err != nil {
		return nil, err
	}
	in := NewProduct{
		Slug: current.Slug, Name: current.Name, Description: current.Description, Color: current.Color,
		Category: current.Category, PriceCents: current.PriceCents, Variants: current.Variants, Images: current.Images,
	}
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	set(&in.Name, u.Name)
	set(&in.Description, u.Description)
	set(&in.Color, u.Color)
	set(&in.Category, u.Category)
	if u.PriceCents != nil {
		in.PriceCents = *u.PriceCents
	}
	if u.Images != nil {
		in.Images = *u.Images
	}
	// Same rules as creating a product.
	p, err := validateNewProduct(in)
	if err != nil {
		return nil, err
	}
	p.ID, p.CreatedAt, p.Variants = current.ID, current.CreatedAt, current.Variants
	if err := s.repository.UpdateProduct(ctx, *p); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *catalogService) SetStock(ctx context.Context, sku string, stock int32) (*Product, error) {
	if stock < 0 || stock > maxStock {
		return nil, invalid("stock must be between 0 and %d", maxStock)
	}
	productID, err := s.repository.SetStock(ctx, sku, stock)
	if err != nil {
		return nil, err
	}
	return s.repository.GetProductByID(ctx, productID)
}

func (s *catalogService) AddSize(ctx context.Context, productID string, size float64, stock int32) (*Product, error) {
	if size < 1 || size > 20 || size*2 != math.Trunc(size*2) {
		return nil, invalid("size %v must be between 1 and 20 in half steps", size)
	}
	if stock < 0 || stock > maxStock {
		return nil, invalid("stock must be between 0 and %d", maxStock)
	}
	p, err := s.GetProduct(ctx, productID)
	if err != nil {
		return nil, err
	}
	if len(p.Variants) >= maxVariants {
		return nil, invalid("a product can have at most %d sizes", maxVariants)
	}
	v := Variant{SKU: SKU(p.Slug, size), Size: size, Stock: stock}
	if err := s.repository.AddVariant(ctx, p.ID, v); err != nil {
		return nil, err
	}
	return s.repository.GetProductByID(ctx, p.ID)
}

// ---------------------------------------------------------------------------
// Postgres
// ---------------------------------------------------------------------------

func (r *postgresRepository) UpdateProduct(ctx context.Context, p Product) (err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	res, err := tx.ExecContext(ctx, `
		UPDATE products SET name = $2, description = $3, color = $4, category_slug = $5, price_cents = $6
		WHERE id = $1`, p.ID, p.Name, p.Description, p.Color, p.Category, p.PriceCents)
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23503" {
			return ErrUnknownCategory
		}
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM product_images WHERE product_id = $1`, p.ID); err != nil {
		return err
	}
	for i, img := range p.Images {
		if _, err = tx.ExecContext(ctx,
			`INSERT INTO product_images (product_id, position, url, alt) VALUES ($1, $2, $3, $4)`,
			p.ID, i, img.URL, img.Alt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *postgresRepository) SetStock(ctx context.Context, sku string, stock int32) (string, error) {
	var productID string
	err := r.db.QueryRowContext(ctx,
		`UPDATE product_variants SET stock = $2 WHERE sku = $1 RETURNING product_id`, sku, stock).Scan(&productID)
	if errors.Is(err, sqlErrNoRows) {
		return "", ErrUnknownSKU
	}
	return productID, err
}

func (r *postgresRepository) AddVariant(ctx context.Context, productID string, v Variant) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO product_variants (sku, product_id, size, stock) VALUES ($1, $2, $3, $4)`,
		v.SKU, productID, v.Size, v.Stock)
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		return ErrSizeExists
	}
	return err
}
