package account

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"

	"github.com/akash1723tripathi/go-microservices/account/pb/pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type grpcServer struct {
	pb.UnimplementedAccountServiceServer
	service Service
}

func ListenGRPC(service Service, port int) error {
	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return err
	}
	server := grpc.NewServer()
	pb.RegisterAccountServiceServer(server, &grpcServer{service: service})
	reflection.Register(server)
	return server.Serve(listener)
}

// toStatus maps domain errors to gRPC codes. Unknown errors are logged and
// returned as Internal without details, so internals never reach clients.
func toStatus(err error) error {
	switch {
	case errors.Is(err, ErrInvalidInput):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, ErrEmailTaken):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, ErrInvalidCredentials):
		return status.Error(codes.Unauthenticated, err.Error())
	case errors.Is(err, ErrRefreshTokenUnknown), errors.Is(err, ErrRefreshTokenReused):
		return status.Error(codes.Unauthenticated, "session expired, please sign in again")
	case errors.Is(err, ErrNotFound):
		return status.Error(codes.NotFound, err.Error())
	default:
		log.Printf("account: internal error: %v", err)
		return status.Error(codes.Internal, "internal error")
	}
}

func toProtoAccount(a Account) *pb.Account {
	return &pb.Account{
		Id:        a.ID,
		Name:      a.Name,
		Email:     a.Email,
		Role:      string(a.Role),
		CreatedAt: timestamppb.New(a.CreatedAt),
	}
}

func toProtoSession(s *Session) *pb.Session {
	return &pb.Session{
		Account:               toProtoAccount(s.Account),
		AccessToken:           s.AccessToken,
		AccessTokenExpiresAt:  timestamppb.New(s.AccessTokenExpiresAt),
		RefreshToken:          s.RefreshToken,
		RefreshTokenExpiresAt: timestamppb.New(s.RefreshTokenExpiresAt),
	}
}

func (s *grpcServer) Register(ctx context.Context, r *pb.RegisterRequest) (*pb.Session, error) {
	session, err := s.service.Register(ctx, r.GetName(), r.GetEmail(), r.GetPassword())
	if err != nil {
		return nil, toStatus(err)
	}
	return toProtoSession(session), nil
}

func (s *grpcServer) Login(ctx context.Context, r *pb.LoginRequest) (*pb.Session, error) {
	session, err := s.service.Login(ctx, r.GetEmail(), r.GetPassword())
	if err != nil {
		return nil, toStatus(err)
	}
	return toProtoSession(session), nil
}

func (s *grpcServer) Refresh(ctx context.Context, r *pb.RefreshRequest) (*pb.Session, error) {
	session, err := s.service.Refresh(ctx, r.GetRefreshToken())
	if err != nil {
		return nil, toStatus(err)
	}
	return toProtoSession(session), nil
}

func (s *grpcServer) Logout(ctx context.Context, r *pb.LogoutRequest) (*pb.LogoutResponse, error) {
	if err := s.service.Logout(ctx, r.GetRefreshToken()); err != nil {
		return nil, toStatus(err)
	}
	return &pb.LogoutResponse{}, nil
}

func (s *grpcServer) GetAccount(ctx context.Context, r *pb.GetAccountRequest) (*pb.GetAccountResponse, error) {
	account, err := s.service.GetAccount(ctx, r.GetId())
	if err != nil {
		return nil, toStatus(err)
	}
	return &pb.GetAccountResponse{Account: toProtoAccount(*account)}, nil
}

func (s *grpcServer) GetAccounts(ctx context.Context, r *pb.GetAccountsRequest) (*pb.GetAccountsResponse, error) {
	result, err := s.service.GetAccounts(ctx, r.GetSkip(), r.GetTake())
	if err != nil {
		return nil, toStatus(err)
	}
	accounts := make([]*pb.Account, 0, len(result))
	for _, a := range result {
		accounts = append(accounts, toProtoAccount(a))
	}
	return &pb.GetAccountsResponse{Accounts: accounts}, nil
}
