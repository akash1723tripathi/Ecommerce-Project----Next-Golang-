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

// GetProductsByIDs is used by the order service to price an order.
func (c *Client) GetProductsByIDs(ctx context.Context, ids []string) ([]Product, error) {
	return c.ListProducts(ctx, ListFilter{IDs: ids, Take: uint64(len(ids))})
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
