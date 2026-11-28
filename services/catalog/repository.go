package catalog

import (
	"context"
	"database/sql"
	"errors"

	"github.com/lib/pq"
)

type Repository interface {
	Close()
	CreateProduct(ctx context.Context, p Product) error
	GetProductByID(ctx context.Context, id string) (*Product, error)
	GetProductBySlug(ctx context.Context, slug string) (*Product, error)
	ListProducts(ctx context.Context, f ListFilter) ([]Product, error)
	ListCategories(ctx context.Context) ([]Category, error)
	ReserveStock(ctx context.Context, orderID string, lines []StockLine) ([]ReservedLine, error)
	ReleaseStock(ctx context.Context, orderID string) (bool, error)
	UpdateProduct(ctx context.Context, p Product) error
	// SetStock returns the product that owns the size.
	SetStock(ctx context.Context, sku string, stock int32) (string, error)
	AddVariant(ctx context.Context, productID string, v Variant) error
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

func (r *postgresRepository) CreateProduct(ctx context.Context, p Product) (err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO products (id, slug, name, description, color, category_slug, price_cents, currency, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		p.ID, p.Slug, p.Name, p.Description, p.Color, p.Category, p.PriceCents, p.Currency, p.CreatedAt)
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) {
			switch pqErr.Code {
			case "23505": // unique_violation on slug
				return ErrSlugTaken
			case "23503": // foreign_key_violation on category
				return ErrUnknownCategory
			}
		}
		return err
	}
	for _, v := range p.Variants {
		if _, err = tx.ExecContext(ctx,
			`INSERT INTO product_variants (sku, product_id, size, stock) VALUES ($1, $2, $3, $4)`,
			v.SKU, p.ID, v.Size, v.Stock); err != nil {
			return err
		}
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

const productColumns = `id, slug, name, description, color, category_slug, price_cents, currency, created_at`

func (r *postgresRepository) getOne(ctx context.Context, where string, arg string) (*Product, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+productColumns+` FROM products WHERE `+where+` = $1`, arg)
	if err != nil {
		return nil, err
	}
	products, err := r.scanProducts(ctx, rows)
	if err != nil {
		return nil, err
	}
	if len(products) == 0 {
		return nil, ErrNotFound
	}
	return &products[0], nil
}

func (r *postgresRepository) GetProductByID(ctx context.Context, id string) (*Product, error) {
	return r.getOne(ctx, "id", id)
}

func (r *postgresRepository) GetProductBySlug(ctx context.Context, slug string) (*Product, error) {
	return r.getOne(ctx, "slug", slug)
}

// ListProducts applies every filter in one query. Search results are ranked
// by relevance; everything else is newest first.
func (r *postgresRepository) ListProducts(ctx context.Context, f ListFilter) ([]Product, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT `+productColumns+`
		FROM products
		WHERE ($1::text[] IS NULL OR id = ANY($1))
		  AND ($2 = '' OR category_slug = $2)
		  AND ($3 = '' OR search @@ websearch_to_tsquery('english', $3))
		  AND ($6::text[] IS NULL OR id IN (SELECT product_id FROM product_variants WHERE sku = ANY($6)))
		ORDER BY
		  CASE WHEN $3 <> '' THEN ts_rank(search, websearch_to_tsquery('english', $3)) END DESC NULLS LAST,
		  created_at DESC, id
		OFFSET $4 LIMIT $5`,
		pq.Array(f.IDs), f.Category, f.Query, f.Skip, f.Take, pq.Array(f.SKUs))
	if err != nil {
		return nil, err
	}
	return r.scanProducts(ctx, rows)
}

// scanProducts reads product rows, then loads all their sizes and images in
// two batched queries (no per-product round trips).
func (r *postgresRepository) scanProducts(ctx context.Context, rows *sql.Rows) ([]Product, error) {
	defer rows.Close()
	products := []Product{}
	index := map[string]int{}
	for rows.Next() {
		var p Product
		if err := rows.Scan(&p.ID, &p.Slug, &p.Name, &p.Description, &p.Color, &p.Category, &p.PriceCents, &p.Currency, &p.CreatedAt); err != nil {
			return nil, err
		}
		index[p.ID] = len(products)
		products = append(products, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(products) == 0 {
		return products, nil
	}
	ids := make([]string, len(products))
	for i, p := range products {
		ids[i] = p.ID
	}

	vrows, err := r.db.QueryContext(ctx,
		`SELECT product_id, sku, size, stock FROM product_variants WHERE product_id = ANY($1) ORDER BY size`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer vrows.Close()
	for vrows.Next() {
		var id string
		var v Variant
		if err := vrows.Scan(&id, &v.SKU, &v.Size, &v.Stock); err != nil {
			return nil, err
		}
		products[index[id]].Variants = append(products[index[id]].Variants, v)
	}
	if err := vrows.Err(); err != nil {
		return nil, err
	}

	irows, err := r.db.QueryContext(ctx,
		`SELECT product_id, url, alt FROM product_images WHERE product_id = ANY($1) ORDER BY position`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer irows.Close()
	for irows.Next() {
		var id string
		var img Image
		if err := irows.Scan(&id, &img.URL, &img.Alt); err != nil {
			return nil, err
		}
		products[index[id]].Images = append(products[index[id]].Images, img)
	}
	return products, irows.Err()
}

func (r *postgresRepository) ListCategories(ctx context.Context) ([]Category, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT slug, name FROM categories ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	categories := []Category{}
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.Slug, &c.Name); err != nil {
			return nil, err
		}
		categories = append(categories, c)
	}
	return categories, rows.Err()
}

var sqlErrNoRows = sql.ErrNoRows
