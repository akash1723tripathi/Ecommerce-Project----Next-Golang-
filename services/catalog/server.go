//go:generate protoc ./catalog.proto --go_out=./pb --go_opt=paths=source_relative --go-grpc_out=./pb --go-grpc_opt=paths=source_relative
package catalog

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"

	"github.com/akash1723tripathi/go-microservices/catalog/pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type grpcServer struct {
	pb.UnimplementedCatalogServiceServer
	service Service
}

func ListenGRPC(s Service, port int) error {
	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return err
	}
	serv := grpc.NewServer()
	pb.RegisterCatalogServiceServer(serv, &grpcServer{service: s})
	reflection.Register(serv)
	return serv.Serve(lis)
}

// toStatus maps domain errors to gRPC codes. Unknown errors are logged and
// returned as Internal without details.
func toStatus(err error) error {
	switch {
	case errors.Is(err, ErrInvalidInput), errors.Is(err, ErrUnknownCategory):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, ErrSlugTaken), errors.Is(err, ErrSizeExists):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrUnknownSKU):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, ErrOutOfStock), errors.Is(err, ErrReservationReleased):
		return status.Error(codes.FailedPrecondition, err.Error())
	default:
		log.Printf("catalog: internal error: %v", err)
		return status.Error(codes.Internal, "internal error")
	}
}

func (s *grpcServer) CreateProduct(ctx context.Context, r *pb.CreateProductRequest) (*pb.Product, error) {
	p, err := s.service.CreateProduct(ctx, NewProduct{
		Slug:        r.GetSlug(),
		Name:        r.GetName(),
		Description: r.GetDescription(),
		Color:       r.GetColor(),
		Category:    r.GetCategory(),
		PriceCents:  r.GetPriceCents(),
		Variants:    variantsFromProto(r.GetVariants()),
		Images:      imagesFromProto(r.GetImages()),
	})
	if err != nil {
		return nil, toStatus(err)
	}
	return toProto(*p), nil
}

func (s *grpcServer) GetProduct(ctx context.Context, r *pb.GetProductRequest) (*pb.Product, error) {
	var p *Product
	var err error
	switch key := r.GetKey().(type) {
	case *pb.GetProductRequest_Id:
		p, err = s.service.GetProduct(ctx, key.Id)
	case *pb.GetProductRequest_Slug:
		p, err = s.service.GetProductBySlug(ctx, key.Slug)
	default:
		return nil, status.Error(codes.InvalidArgument, "id or slug is required")
	}
	if err != nil {
		return nil, toStatus(err)
	}
	return toProto(*p), nil
}

func (s *grpcServer) ListProducts(ctx context.Context, r *pb.ListProductsRequest) (*pb.ListProductsResponse, error) {
	products, err := s.service.ListProducts(ctx, ListFilter{
		IDs:      r.GetIds(),
		SKUs:     r.GetSkus(),
		Category: r.GetCategory(),
		Query:    r.GetQuery(),
		Skip:     r.GetSkip(),
		Take:     r.GetTake(),
	})
	if err != nil {
		return nil, toStatus(err)
	}
	out := make([]*pb.Product, 0, len(products))
	for _, p := range products {
		out = append(out, toProto(p))
	}
	return &pb.ListProductsResponse{Products: out}, nil
}

func (s *grpcServer) ListCategories(ctx context.Context, _ *pb.ListCategoriesRequest) (*pb.ListCategoriesResponse, error) {
	categories, err := s.service.ListCategories(ctx)
	if err != nil {
		return nil, toStatus(err)
	}
	out := make([]*pb.Category, 0, len(categories))
	for _, c := range categories {
		out = append(out, &pb.Category{Slug: c.Slug, Name: c.Name})
	}
	return &pb.ListCategoriesResponse{Categories: out}, nil
}

func (s *grpcServer) ReserveStock(ctx context.Context, r *pb.ReserveStockRequest) (*pb.ReserveStockResponse, error) {
	lines := make([]StockLine, 0, len(r.GetLines()))
	for _, l := range r.GetLines() {
		lines = append(lines, StockLine{SKU: l.GetSku(), Quantity: l.GetQuantity()})
	}
	reserved, err := s.service.ReserveStock(ctx, r.GetOrderId(), lines)
	if err != nil {
		return nil, toStatus(err)
	}
	out := make([]*pb.ReservedLine, 0, len(reserved))
	for _, l := range reserved {
		out = append(out, &pb.ReservedLine{Sku: l.SKU, ProductId: l.ProductID, Name: l.Name, Size: l.Size,
			UnitPriceCents: l.UnitPriceCents, Currency: l.Currency, Quantity: l.Quantity})
	}
	return &pb.ReserveStockResponse{Lines: out}, nil
}

func (s *grpcServer) ReleaseStock(ctx context.Context, r *pb.ReleaseStockRequest) (*pb.ReleaseStockResponse, error) {
	released, err := s.service.ReleaseStock(ctx, r.GetOrderId())
	if err != nil {
		return nil, toStatus(err)
	}
	return &pb.ReleaseStockResponse{Released: released}, nil
}

func toProto(p Product) *pb.Product {
	variants := make([]*pb.Variant, 0, len(p.Variants))
	for _, v := range p.Variants {
		variants = append(variants, &pb.Variant{Sku: v.SKU, Size: v.Size, Stock: v.Stock})
	}
	images := make([]*pb.Image, 0, len(p.Images))
	for _, img := range p.Images {
		images = append(images, &pb.Image{Url: img.URL, Alt: img.Alt})
	}
	return &pb.Product{
		Id:          p.ID,
		Slug:        p.Slug,
		Name:        p.Name,
		Description: p.Description,
		Color:       p.Color,
		Category:    p.Category,
		PriceCents:  p.PriceCents,
		Currency:    p.Currency,
		Variants:    variants,
		Images:      images,
		CreatedAt:   timestamppb.New(p.CreatedAt),
	}
}

func fromProto(p *pb.Product) Product {
	return Product{
		ID:          p.GetId(),
		Slug:        p.GetSlug(),
		Name:        p.GetName(),
		Description: p.GetDescription(),
		Color:       p.GetColor(),
		Category:    p.GetCategory(),
		PriceCents:  p.GetPriceCents(),
		Currency:    p.GetCurrency(),
		Variants:    variantsFromProto(p.GetVariants()),
		Images:      imagesFromProto(p.GetImages()),
		CreatedAt:   p.GetCreatedAt().AsTime(),
	}
}

func variantsFromProto(vs []*pb.Variant) []Variant {
	out := make([]Variant, 0, len(vs))
	for _, v := range vs {
		out = append(out, Variant{SKU: v.GetSku(), Size: v.GetSize(), Stock: v.GetStock()})
	}
	return out
}

func imagesFromProto(is []*pb.Image) []Image {
	out := make([]Image, 0, len(is))
	for _, img := range is {
		out = append(out, Image{URL: img.GetUrl(), Alt: img.GetAlt()})
	}
	return out
}

func (s *grpcServer) UpdateProduct(ctx context.Context, r *pb.UpdateProductRequest) (*pb.Product, error) {
	u := ProductUpdate{Name: r.Name, Description: r.Description, Color: r.Color, Category: r.Category, PriceCents: r.PriceCents}
	if r.GetReplaceImages() {
		images := imagesFromProto(r.GetImages())
		u.Images = &images
	}
	p, err := s.service.UpdateProduct(ctx, r.GetId(), u)
	if err != nil {
		return nil, toStatus(err)
	}
	return toProto(*p), nil
}

func (s *grpcServer) SetStock(ctx context.Context, r *pb.SetStockRequest) (*pb.Product, error) {
	p, err := s.service.SetStock(ctx, r.GetSku(), r.GetStock())
	if err != nil {
		return nil, toStatus(err)
	}
	return toProto(*p), nil
}

func (s *grpcServer) AddSize(ctx context.Context, r *pb.AddSizeRequest) (*pb.Product, error) {
	p, err := s.service.AddSize(ctx, r.GetProductId(), r.GetSize(), r.GetStock())
	if err != nil {
		return nil, toStatus(err)
	}
	return toProto(*p), nil
}
