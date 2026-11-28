package graphql

import (
	"context"
	"math"
	"strings"

	"github.com/akash1723tripathi/go-microservices/catalog"
	"github.com/akash1723tripathi/go-microservices/order"
)

// Admin-only reads and writes used by apps/admin. Every resolver starts with
// requireAdmin; the services behind them trust the gateway to have checked.

func (r *queryResolver) AdminOrders(ctx context.Context, status *OrderStatus, pagination *PaginationInput) (*OrderPage, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	skip, take := bounds(pagination)
	f := order.OrderFilter{Skip: skip, Take: take}
	if status != nil {
		f.Status = order.Status(strings.ToLower(string(*status)))
	}
	orders, total, err := r.server.orderClient.ListOrders(ctx, f)
	if err != nil {
		return nil, fromGRPC(err)
	}
	page := &OrderPage{Items: make([]*Order, 0, len(orders)), Total: int(total)}
	for _, o := range orders {
		page.Items = append(page.Items, orderModel(o))
	}
	return page, nil
}

func (r *queryResolver) OrderStats(ctx context.Context) (*OrderStats, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	st, err := r.server.orderClient.Stats(ctx)
	if err != nil {
		return nil, fromGRPC(err)
	}
	out := &OrderStats{RevenueCents: int(st.RevenueCents), Revenue: float64(st.RevenueCents) / 100, Currency: st.Currency}
	for _, c := range st.ByStatus {
		out.ByStatus = append(out.ByStatus, &OrderStatusCount{
			Status: OrderStatus(strings.ToUpper(string(c.Status))), Orders: int(c.Orders), TotalCents: int(c.TotalCents),
		})
	}
	return out, nil
}

func (r *mutationResolver) UpdateProduct(ctx context.Context, id string, in ProductUpdateInput) (*Product, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	u := catalog.ProductUpdate{Name: in.Name, Description: in.Description, Color: in.Color, Category: in.Category}
	if in.PriceCents != nil {
		cents := int64(*in.PriceCents)
		u.PriceCents = &cents
	}
	if in.Images != nil {
		images := make([]catalog.Image, 0, len(in.Images))
		for _, img := range in.Images {
			images = append(images, catalog.Image{URL: img.URL, Alt: deref(img.Alt)})
		}
		u.Images = &images
	}
	ctx, cancel := context.WithTimeout(ctx, mutationTimeout)
	defer cancel()
	p, err := r.server.catalogClient.UpdateProduct(ctx, id, u)
	if err != nil {
		return nil, fromGRPC(err)
	}
	return productModel(*p), nil
}

func (r *mutationResolver) SetStock(ctx context.Context, sku string, stock int) (*Product, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	if stock < 0 || stock > math.MaxInt32 {
		return nil, errBadInput("stock must be zero or more")
	}
	p, err := r.server.catalogClient.SetStock(ctx, sku, int32(stock))
	if err != nil {
		return nil, fromGRPC(err)
	}
	return productModel(*p), nil
}

func (r *mutationResolver) AddProductSize(ctx context.Context, productID string, size float64, stock int) (*Product, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	if stock < 0 || stock > math.MaxInt32 {
		return nil, errBadInput("stock must be zero or more")
	}
	p, err := r.server.catalogClient.AddSize(ctx, productID, size, int32(stock))
	if err != nil {
		return nil, fromGRPC(err)
	}
	return productModel(*p), nil
}
