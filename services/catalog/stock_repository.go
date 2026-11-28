package catalog

import (
	"context"
	"database/sql"
	"errors"
)

func (r *postgresRepository) ReserveStock(ctx context.Context, orderID string, lines []StockLine) (_ []ReservedLine, err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	// Replay: this order already holds stock, so return what it holds.
	existing, released, err := reservationsFor(ctx, tx, orderID)
	if err != nil {
		return nil, err
	}
	if len(existing) > 0 {
		if released {
			return nil, ErrReservationReleased
		}
		return existing, tx.Commit()
	}

	reserved := make([]ReservedLine, 0, len(lines))
	for _, l := range lines {
		var stock int32
		rl := ReservedLine{SKU: l.SKU, Quantity: l.Quantity}
		// FOR UPDATE locks this size until commit, so two orders cannot both
		// take the last pair.
		err = tx.QueryRowContext(ctx, `
			SELECT v.stock, v.size, p.id, p.name, p.price_cents, p.currency
			FROM product_variants v JOIN products p ON p.id = v.product_id
			WHERE v.sku = $1
			FOR UPDATE OF v`, l.SKU).
			Scan(&stock, &rl.Size, &rl.ProductID, &rl.Name, &rl.UnitPriceCents, &rl.Currency)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUnknownSKU
		}
		if err != nil {
			return nil, err
		}
		if stock < l.Quantity {
			return nil, &OutOfStockError{SKU: l.SKU, Available: stock}
		}
		if _, err = tx.ExecContext(ctx, `UPDATE product_variants SET stock = stock - $2 WHERE sku = $1`, l.SKU, l.Quantity); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO stock_reservations (order_id, sku, product_id, name, size, unit_price_cents, currency, quantity)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			orderID, rl.SKU, rl.ProductID, rl.Name, rl.Size, rl.UnitPriceCents, rl.Currency, rl.Quantity); err != nil {
			return nil, err
		}
		reserved = append(reserved, rl)
	}
	return reserved, tx.Commit()
}

func reservationsFor(ctx context.Context, tx *sql.Tx, orderID string) ([]ReservedLine, bool, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT sku, product_id, name, size, unit_price_cents, currency, quantity, released_at IS NOT NULL
		FROM stock_reservations WHERE order_id = $1 ORDER BY sku`, orderID)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var lines []ReservedLine
	released := false
	for rows.Next() {
		var l ReservedLine
		var rel bool
		if err := rows.Scan(&l.SKU, &l.ProductID, &l.Name, &l.Size, &l.UnitPriceCents, &l.Currency, &l.Quantity, &rel); err != nil {
			return nil, false, err
		}
		released = released || rel
		lines = append(lines, l)
	}
	return lines, released, rows.Err()
}

func (r *postgresRepository) ReleaseStock(ctx context.Context, orderID string) (_ bool, err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	rows, err := tx.QueryContext(ctx, `
		SELECT sku, quantity FROM stock_reservations
		WHERE order_id = $1 AND released_at IS NULL
		ORDER BY sku FOR UPDATE`, orderID)
	if err != nil {
		return false, err
	}
	var lines []StockLine
	for rows.Next() {
		var l StockLine
		if err = rows.Scan(&l.SKU, &l.Quantity); err != nil {
			rows.Close()
			return false, err
		}
		lines = append(lines, l)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return false, err
	}
	for _, l := range lines {
		if _, err = tx.ExecContext(ctx, `UPDATE product_variants SET stock = stock + $2 WHERE sku = $1`, l.SKU, l.Quantity); err != nil {
			return false, err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE stock_reservations SET released_at = now() WHERE order_id = $1 AND released_at IS NULL`, orderID); err != nil {
		return false, err
	}
	return len(lines) > 0, tx.Commit()
}
