package order

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"

	"github.com/akash1723tripathi/go-microservices/order/pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type grpcServer struct {
	pb.UnimplementedOrderServiceServer
	service Service
}

func ListenGRPC(s Service, port int) error {
	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return err
	}
	server := grpc.NewServer()
	pb.RegisterOrderServiceServer(server, &grpcServer{service: s})
	reflection.Register(server)
	return server.Serve(lis)
}

// toStatus maps domain errors to gRPC codes. Status errors coming back from the
// account and catalog services (e.g. out of stock) pass through unchanged.
func toStatus(err error) error {
	switch {
	case errors.Is(err, ErrInvalidParameter):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, ErrNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, ErrInvalidTransition):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, ErrNotAllowed):
		return status.Error(codes.PermissionDenied, err.Error())
	case errors.Is(err, ErrConcurrentUpdate):
		return status.Error(codes.Aborted, err.Error())
	}
	if _, ok := status.FromError(err); ok {
		return err
	}
	log.Printf("order: internal error: %v", err)
	return status.Error(codes.Internal, "internal error")
}

func toProto(o Order) *pb.Order {
	lines := make([]*pb.OrderLine, 0, len(o.Lines))
	for _, l := range o.Lines {
		lines = append(lines, &pb.OrderLine{Sku: l.SKU, ProductId: l.ProductID, Name: l.Name, Size: l.Size,
			UnitPriceCents: l.UnitPriceCents, Quantity: l.Quantity})
	}
	return &pb.Order{
		Id:              o.ID,
		AccountId:       o.AccountID,
		Status:          string(o.Status),
		TotalCents:      o.TotalCents,
		SubtotalCents:   o.SubtotalCents,
		ShippingCents:   o.ShippingCents,
		ShippingMethod:  o.ShippingID,
		Email:           o.Email,
		ShippingAddress: addressToProto(o.Address),
		Currency:        o.Currency,
		Lines:           lines,
		CreatedAt:       timestamppb.New(o.CreatedAt),
		UpdatedAt:       timestamppb.New(o.UpdatedAt),
	}
}

func fromProto(p *pb.Order) *Order {
	o := &Order{
		ID:         p.GetId(),
		AccountID:  p.GetAccountId(),
		Status:     Status(p.GetStatus()),
		TotalCents: p.GetTotalCents(),
		Currency:   p.GetCurrency(),
		CreatedAt:  p.GetCreatedAt().AsTime(),
		UpdatedAt:  p.GetUpdatedAt().AsTime(),

		SubtotalCents: p.GetSubtotalCents(),
		ShippingCents: p.GetShippingCents(),
		ShippingID:    p.GetShippingMethod(),
		Email:         p.GetEmail(),
		Address:       addressFromProto(p.GetShippingAddress()),
	}
	for _, l := range p.GetLines() {
		o.Lines = append(o.Lines, Line{SKU: l.GetSku(), ProductID: l.GetProductId(), Name: l.GetName(), Size: l.GetSize(),
			UnitPriceCents: l.GetUnitPriceCents(), Quantity: l.GetQuantity()})
	}
	return o
}

func (s *grpcServer) PlaceOrder(ctx context.Context, r *pb.PlaceOrderRequest) (*pb.Order, error) {
	lines := make([]LineRequest, 0, len(r.GetLines()))
	for _, l := range r.GetLines() {
		lines = append(lines, LineRequest{SKU: l.GetSku(), Quantity: l.GetQuantity()})
	}
	delivery := Delivery{Email: r.GetEmail(), MethodID: r.GetShippingMethod()}
	if a := addressFromProto(r.GetShippingAddress()); a != nil {
		delivery.Address = *a
	}
	o, err := s.service.PlaceOrder(ctx, r.GetAccountId(), lines, delivery)
	if err != nil {
		return nil, toStatus(err)
	}
	return toProto(*o), nil
}

func (s *grpcServer) GetOrder(ctx context.Context, r *pb.GetOrderRequest) (*pb.Order, error) {
	o, err := s.service.GetOrder(ctx, r.GetId())
	if err != nil {
		return nil, toStatus(err)
	}
	return toProto(*o), nil
}

func (s *grpcServer) GetOrders(ctx context.Context, r *pb.GetOrdersRequest) (*pb.GetOrdersResponse, error) {
	orders, total, err := s.service.ListOrders(ctx, OrderFilter{
		AccountID: r.GetAccountId(), Status: Status(r.GetStatus()), Skip: r.GetSkip(), Take: r.GetTake(),
	})
	if err != nil {
		return nil, toStatus(err)
	}
	out := make([]*pb.Order, 0, len(orders))
	for _, o := range orders {
		out = append(out, toProto(o))
	}
	return &pb.GetOrdersResponse{Orders: out, Total: uint64(total)}, nil
}

func (s *grpcServer) UpdateStatus(ctx context.Context, r *pb.UpdateStatusRequest) (*pb.Order, error) {
	o, err := s.service.UpdateStatus(ctx, r.GetId(), Status(r.GetStatus()), r.GetByCustomer())
	if err != nil {
		return nil, toStatus(err)
	}
	return toProto(*o), nil
}

func addressToProto(a *Address) *pb.Address {
	if a == nil {
		return nil
	}
	return &pb.Address{FirstName: a.FirstName, LastName: a.LastName, Company: a.Company, Street1: a.Street1,
		Street2: a.Street2, City: a.City, PostalCode: a.PostalCode, CountryArea: a.CountryArea, Country: a.Country, Phone: a.Phone}
}

func addressFromProto(a *pb.Address) *Address {
	if a == nil {
		return nil
	}
	return &Address{FirstName: a.GetFirstName(), LastName: a.GetLastName(), Company: a.GetCompany(), Street1: a.GetStreet1(),
		Street2: a.GetStreet2(), City: a.GetCity(), PostalCode: a.GetPostalCode(), CountryArea: a.GetCountryArea(),
		Country: a.GetCountry(), Phone: a.GetPhone()}
}

func (s *grpcServer) GetStats(ctx context.Context, _ *pb.GetStatsRequest) (*pb.Stats, error) {
	st, err := s.service.Stats(ctx)
	if err != nil {
		return nil, toStatus(err)
	}
	out := &pb.Stats{RevenueCents: st.RevenueCents, Currency: st.Currency}
	for _, c := range st.ByStatus {
		out.ByStatus = append(out.ByStatus, &pb.StatusCount{Status: string(c.Status), Orders: c.Orders, TotalCents: c.TotalCents})
	}
	return out, nil
}
