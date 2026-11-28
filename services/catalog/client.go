package catalog

import (
	"context"

	"github.com/akash1723tripathi/go-microservices/catalog/pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type Client struct {
	conn    *grpc.ClientConn
	service pb.CatalogServiceClient
}

func NewClient(url string) (*Client, error) {
	conn, err := grpc.NewClient(url, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}
	return &Client{conn, pb.NewCatalogServiceClient(conn)}, nil
}

func (c *Client) Close() {
	c.conn.Close()
}

func (c *Client) CreateProduct(ctx context.Context, in NewProduct) (*Product, error) {
	variants := make([]*pb.Variant, 0, len(in.Variants))
	for _, v := range in.Variants {
		variants = append(variants, &pb.Variant{Size: v.Size, Stock: v.Stock})
	}
	images := make([]*pb.Image, 0, len(in.Images))
	for _, img := range in.Images {
		images = append(images, &pb.Image{Url: img.URL, Alt: img.Alt})
	}
	r, err := c.service.CreateProduct(ctx, &pb.CreateProductRequest{
		Slug:        in.Slug,
		Name:        in.Name,
		Description: in.Description,
		Color:       in.Color,
		Category:    in.Category,
		PriceCents:  in.PriceCents,
		Variants:    variants,
		Images:      images,
	})
	if err != nil {
		return nil, err
	}
	p := fromProto(r)
	return &p, nil
}

func (c *Client) GetProduct(ctx context.Context, id string) (*Product, error) {
	return c.get(ctx, &pb.GetProductRequest{Key: &pb.GetProductRequest_Id{Id: id}})
}

func (c *Client) GetProductBySlug(ctx context.Context, slug string) (*Product, error) {
	return c.get(ctx, &pb.GetProductRequest{Key: &pb.GetProductRequest_Slug{Slug: slug}})
}

func (c *Client) get(ctx context.Context, req *pb.GetProductRequest) (*Product, error) {
	r, err := c.service.GetProduct(ctx, req)
	if err != nil {
		return nil, err
	}
	p := fromProto(r)
	return &p, nil
}

func (c *Client) ListProducts(ctx context.Context, f ListFilter) ([]Product, error) {
	r, err := c.service.ListProducts(ctx, &pb.ListProductsRequest{
		Ids:      f.IDs,
		Skus:     f.SKUs,
		Category: f.Category,
		Query:    f.Query,
		Skip:     f.Skip,
		Take:     f.Take,
	})
	if err != nil {
		return nil, err
	}
	products := make([]Product, 0, len(r.GetProducts()))
	for _, p := range r.GetProducts() {
		products = append(products, fromProto(p))
	}
	return products, nil
}

// GetProductsBySKUs returns the products that own the given sizes.
func (c *Client) GetProductsBySKUs(ctx context.Context, skus []string) ([]Product, error) {
	return c.ListProducts(ctx, ListFilter{SKUs: skus, Take: MaxTake})
}

func (c *Client) ReserveStock(ctx context.Context, orderID string, lines []StockLine) ([]ReservedLine, error) {
	req := &pb.ReserveStockRequest{OrderId: orderID}
	for _, l := range lines {
		req.Lines = append(req.Lines, &pb.StockLine{Sku: l.SKU, Quantity: l.Quantity})
	}
	r, err := c.service.ReserveStock(ctx, req)
	if err != nil {
		return nil, err
	}
	out := make([]ReservedLine, 0, len(r.GetLines()))
	for _, l := range r.GetLines() {
		out = append(out, ReservedLine{SKU: l.GetSku(), ProductID: l.GetProductId(), Name: l.GetName(), Size: l.GetSize(),
			UnitPriceCents: l.GetUnitPriceCents(), Currency: l.GetCurrency(), Quantity: l.GetQuantity()})
	}
	return out, nil
}

func (c *Client) ReleaseStock(ctx context.Context, orderID string) (bool, error) {
	r, err := c.service.ReleaseStock(ctx, &pb.ReleaseStockRequest{OrderId: orderID})
	if err != nil {
		return false, err
	}
	return r.GetReleased(), nil
}

func (c *Client) ListCategories(ctx context.Context) ([]Category, error) {
	r, err := c.service.ListCategories(ctx, &pb.ListCategoriesRequest{})
	if err != nil {
		return nil, err
	}
	categories := make([]Category, 0, len(r.GetCategories()))
	for _, cat := range r.GetCategories() {
		categories = append(categories, Category{Slug: cat.GetSlug(), Name: cat.GetName()})
	}
	return categories, nil
}

func (c *Client) UpdateProduct(ctx context.Context, id string, u ProductUpdate) (*Product, error) {
	req := &pb.UpdateProductRequest{Id: id, Name: u.Name, Description: u.Description, Color: u.Color,
		Category: u.Category, PriceCents: u.PriceCents}
	if u.Images != nil {
		req.ReplaceImages = true
		for _, img := range *u.Images {
			req.Images = append(req.Images, &pb.Image{Url: img.URL, Alt: img.Alt})
		}
	}
	r, err := c.service.UpdateProduct(ctx, req)
	if err != nil {
		return nil, err
	}
	p := fromProto(r)
	return &p, nil
}

func (c *Client) SetStock(ctx context.Context, sku string, stock int32) (*Product, error) {
	r, err := c.service.SetStock(ctx, &pb.SetStockRequest{Sku: sku, Stock: stock})
	if err != nil {
		return nil, err
	}
	p := fromProto(r)
	return &p, nil
}

func (c *Client) AddSize(ctx context.Context, productID string, size float64, stock int32) (*Product, error) {
	r, err := c.service.AddSize(ctx, &pb.AddSizeRequest{ProductId: productID, Size: size, Stock: stock})
	if err != nil {
		return nil, err
	}
	p := fromProto(r)
	return &p, nil
}
