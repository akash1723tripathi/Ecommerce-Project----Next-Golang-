package order

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	_ "github.com/lib/pq"
)

var ErrNotFound = errors.New("order not found")

type Repository interface {
	Close()
	// PutOrder saves the order and its outbox events in one transaction.
	PutOrder(ctx context.Context, o Order, events ...OutboxEvent) error
	GetOrderByID(ctx context.Context, id string) (*Order, error)
	ListOrdersByAccountID(ctx context.Context, accountID string, skip, take uint64) ([]Order, error)
	// UpdateStatus changes the status only if it is still `from`; it reports
	// whether a row was updated.
	UpdateStatus(ctx context.Context, id string, from, to Status, at time.Time, events ...OutboxEvent) (bool, error)
	// ListPendingBefore returns IDs of pending orders created before cutoff.
	ListPendingBefore(ctx context.Context, cutoff time.Time, limit int) ([]string, error)
	ListOrders(ctx context.Context, f OrderFilter) ([]Order, int64, error)
	CountByStatus(ctx context.Context) ([]StatusCount, error)
}

type postgresRepository struct{ db *sql.DB }

func NewPostgresRepository(url string) (Repository, error) {
	db, err := sql.Open("postgres", url)
	if err != nil {
		return nil, err
	}
	if err = db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return &postgresRepository{db: db}, nil
}

func (r *postgresRepository) Close() { _ = r.db.Close() }

func (r *postgresRepository) PutOrder(ctx context.Context, o Order, events ...OutboxEvent) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var address []byte
	if o.Address != nil {
		if address, err = json.Marshal(o.Address); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO orders (id, account_id, status, total_cents, subtotal_cents, shipping_cents, shipping_method,
		  email, shipping_address, currency, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		o.ID, o.AccountID, o.Status, o.TotalCents, o.SubtotalCents, o.ShippingCents, o.ShippingID,
		o.Email, address, o.Currency, o.CreatedAt, o.UpdatedAt)
	if err != nil {
		return err
	}
	for _, l := range o.Lines {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO order_lines (order_id, sku, product_id, name, size, unit_price_cents, quantity)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			o.ID, l.SKU, l.ProductID, l.Name, l.Size, l.UnitPriceCents, l.Quantity)
		if err != nil {
			return err
		}
	}
	if err := insertOutbox(ctx, tx, events); err != nil {
		return err
	}
	return tx.Commit()
}

const orderSelect = `SELECT o.id, o.account_id, o.status, o.total_cents, o.subtotal_cents, o.shipping_cents,
 o.shipping_method, o.email, o.shipping_address, o.currency, o.created_at, o.updated_at,
 l.sku, l.product_id, l.name, l.size, l.unit_price_cents, l.quantity
 FROM orders o JOIN order_lines l ON l.order_id = o.id`

func scanOrders(rows *sql.Rows) ([]Order, error) {
	byID := make(map[string]int)
	orders := make([]Order, 0)
	for rows.Next() {
		var o Order
		var l Line
		var address []byte
		if err := rows.Scan(&o.ID, &o.AccountID, &o.Status, &o.TotalCents, &o.SubtotalCents, &o.ShippingCents,
			&o.ShippingID, &o.Email, &address, &o.Currency, &o.CreatedAt, &o.UpdatedAt,
			&l.SKU, &l.ProductID, &l.Name, &l.Size, &l.UnitPriceCents, &l.Quantity); err != nil {
			return nil, err
		}
		if len(address) > 0 {
			o.Address = &Address{}
			if err := json.Unmarshal(address, o.Address); err != nil {
				return nil, err
			}
		}
		idx, ok := byID[o.ID]
		if !ok {
			idx = len(orders)
			byID[o.ID] = idx
			orders = append(orders, o)
		}
		orders[idx].Lines = append(orders[idx].Lines, l)
	}
	return orders, rows.Err()
}

func (r *postgresRepository) GetOrderByID(ctx context.Context, id string) (*Order, error) {
	rows, err := r.db.QueryContext(ctx, orderSelect+` WHERE o.id = $1 ORDER BY l.sku`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	orders, err := scanOrders(rows)
	if err != nil {
		return nil, err
	}
	if len(orders) == 0 {
		return nil, ErrNotFound
	}
	return &orders[0], nil
}

func (r *postgresRepository) ListOrdersByAccountID(ctx context.Context, accountID string, skip, take uint64) ([]Order, error) {
	rows, err := r.db.QueryContext(ctx, orderSelect+`
		WHERE o.id IN (SELECT id FROM orders WHERE account_id = $1 ORDER BY created_at DESC OFFSET $2 LIMIT $3)
		ORDER BY o.created_at DESC, o.id, l.sku`, accountID, skip, take)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanOrders(rows)
}

func (r *postgresRepository) UpdateStatus(ctx context.Context, id string, from, to Status, at time.Time, events ...OutboxEvent) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`UPDATE orders SET status = $3, updated_at = $4 WHERE id = $1 AND status = $2`, id, from, to, at)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return false, err
	}
	if err := insertOutbox(ctx, tx, events); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func insertOutbox(ctx context.Context, tx *sql.Tx, events []OutboxEvent) error {
	for _, e := range events {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO outbox (event_id, topic, key, payload) VALUES ($1, $2, $3, $4)`,
			e.ID, e.Topic, e.Key, e.Payload); err != nil {
			return err
		}
	}
	return nil
}

func (r *postgresRepository) ListPendingBefore(ctx context.Context, cutoff time.Time, limit int) ([]string, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id FROM orders WHERE status = 'pending' AND created_at < $1 ORDER BY created_at LIMIT $2`, cutoff, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *postgresRepository) ListOrders(ctx context.Context, f OrderFilter) ([]Order, int64, error) {
	const where = `($1 = '' OR account_id = $1) AND ($2 = '' OR status = $2)`
	var total int64
	if err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM orders WHERE `+where, f.AccountID, string(f.Status)).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.QueryContext(ctx, orderSelect+`
		WHERE o.id IN (SELECT id FROM orders WHERE `+where+` ORDER BY created_at DESC, id OFFSET $3 LIMIT $4)
		ORDER BY o.created_at DESC, o.id, l.sku`, f.AccountID, string(f.Status), f.Skip, f.Take)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	orders, err := scanOrders(rows)
	return orders, total, err
}

func (r *postgresRepository) CountByStatus(ctx context.Context) ([]StatusCount, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT status, count(*), COALESCE(sum(total_cents), 0) FROM orders GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StatusCount
	for rows.Next() {
		var c StatusCount
		if err := rows.Scan(&c.Status, &c.Orders, &c.TotalCents); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
