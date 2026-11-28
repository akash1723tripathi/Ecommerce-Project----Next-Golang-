package graphql

import (
	"context"
	"fmt"

	"github.com/akash1723tripathi/go-microservices/cart"
	"github.com/akash1723tripathi/go-microservices/catalog"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func errOutOfStock(sku string, stock int32) error {
	if stock <= 0 {
		return gqlError(codeFailedPrecondition, fmt.Sprintf("%s is sold out", sku))
	}
	return gqlError(codeFailedPrecondition, fmt.Sprintf("only %d left of %s", stock, sku))
}

func (r *queryResolver) Cart(ctx context.Context, id string) (*Cart, error) {
	c, err := r.server.cartClient.GetCart(ctx, id)
	if status.Code(err) == codes.NotFound {
		return nil, nil
	}
	if err != nil {
		return nil, fromGRPC(err)
	}
	return r.server.cartModel(ctx, c)
}

func (r *mutationResolver) CartCreate(ctx context.Context) (*Cart, error) {
	c, err := r.server.cartClient.CreateCart(ctx)
	if err != nil {
		return nil, fromGRPC(err)
	}
	return r.server.cartModel(ctx, c)
}

func (r *mutationResolver) CartAddItem(ctx context.Context, cartID, sku string, quantity int) (*Cart, error) {
	if quantity < 1 || quantity > cart.MaxQuantity {
		return nil, errBadInput(fmt.Sprintf("quantity must be between 1 and %d", cart.MaxQuantity))
	}
	c, err := r.server.cartClient.GetCart(ctx, cartID)
	if err != nil {
		return nil, fromGRPC(err)
	}
	total := quantity
	for _, l := range c.Lines {
		if l.SKU == sku {
			total += int(l.Quantity)
		}
	}
	return r.setQuantity(ctx, cartID, sku, total)
}

func (r *mutationResolver) CartUpdateItem(ctx context.Context, cartID, sku string, quantity int) (*Cart, error) {
	return r.setQuantity(ctx, cartID, sku, quantity)
}

func (r *mutationResolver) CartRemoveItem(ctx context.Context, cartID, sku string) (*Cart, error) {
	return r.setQuantity(ctx, cartID, sku, 0)
}

// setQuantity checks the size exists and has stock before writing the cart.
// This is a friendly early check; the hard guarantee is the stock
// reservation at checkout.
func (r *mutationResolver) setQuantity(ctx context.Context, cartID, sku string, quantity int) (*Cart, error) {
	if quantity < 0 || quantity > cart.MaxQuantity {
		return nil, errBadInput(fmt.Sprintf("you can add at most %d pairs of one size", cart.MaxQuantity))
	}
	if quantity > 0 {
		_, v, err := r.server.findVariant(ctx, sku)
		if err != nil {
			return nil, err
		}
		if int(v.Stock) < quantity {
			return nil, errOutOfStock(sku, v.Stock)
		}
	}
	// Changing the lines unlinks the cart's pending order (the cart service
	// does that); cancel the order too so its stock is free right away.
	if current, err := r.server.cartClient.GetCart(ctx, cartID); err == nil && current.OrderID != "" {
		r.server.releasePendingOrder(ctx, current.OrderID)
	}
	c, err := r.server.cartClient.SetQuantity(ctx, cartID, sku, int32(quantity))
	if err != nil {
		return nil, fromGRPC(err)
	}
	return r.server.cartModel(ctx, c)
}

func (s *Server) findVariant(ctx context.Context, sku string) (*catalog.Product, *catalog.Variant, error) {
	products, err := s.catalogClient.GetProductsBySKUs(ctx, []string{sku})
	if err != nil {
		return nil, nil, fromGRPC(err)
	}
	for i := range products {
		for j := range products[i].Variants {
			if products[i].Variants[j].SKU == sku {
				return &products[i], &products[i].Variants[j], nil
			}
		}
	}
	return nil, nil, gqlError(codeNotFound, "no product has size "+sku)
}

// cartModel prices the cart from the live catalog in one batched lookup.
// Sizes that no longer exist in the catalog are left out.
func (s *Server) cartModel(ctx context.Context, c *cart.Cart) (*Cart, error) {
	out := &Cart{ID: c.ID, Lines: []*CartLine{}, Currency: catalog.DefaultCurrency}
	if len(c.Lines) == 0 {
		fillCheckout(out, c)
		return out, nil
	}
	skus := make([]string, len(c.Lines))
	for i, l := range c.Lines {
		skus[i] = l.SKU
	}
	products, err := s.catalogClient.GetProductsBySKUs(ctx, skus)
	if err != nil {
		return nil, fromGRPC(err)
	}
	type match struct {
		product catalog.Product
		variant catalog.Variant
	}
	bySKU := map[string]match{}
	for _, p := range products {
		for _, v := range p.Variants {
			bySKU[v.SKU] = match{p, v}
		}
	}
	out.CheckoutReady = true
	for _, l := range c.Lines {
		m, ok := bySKU[l.SKU]
		if !ok {
			continue
		}
		line := &CartLine{
			Sku:            l.SKU,
			Quantity:       int(l.Quantity),
			Size:           m.variant.Size,
			Product:        productModel(m.product),
			UnitPriceCents: int(m.product.PriceCents),
			TotalCents:     int(m.product.PriceCents) * int(l.Quantity),
			Stock:          int(m.variant.Stock),
			Available:      m.variant.Stock >= l.Quantity,
		}
		out.Lines = append(out.Lines, line)
		out.TotalQuantity += line.Quantity
		out.SubtotalCents += line.TotalCents
		out.Currency = m.product.Currency
		out.CheckoutReady = out.CheckoutReady && line.Available
	}
	out.CheckoutReady = out.CheckoutReady && len(out.Lines) > 0
	out.Subtotal = float64(out.SubtotalCents) / 100
	fillCheckout(out, c)
	return out, nil
}
