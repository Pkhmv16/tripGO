package trip

import (
	"context"

	tripv1 "github.com/Pkhmv16/tripGO/internal/generated/trip/v1"
	"github.com/Pkhmv16/tripGO/internal/grpc/trip/addposition"
	"github.com/Pkhmv16/tripGO/internal/grpc/trip/create"
	"github.com/Pkhmv16/tripGO/internal/grpc/trip/finish"
	"github.com/Pkhmv16/tripGO/internal/grpc/trip/get"
	"github.com/Pkhmv16/tripGO/internal/grpc/trip/listpositions"
)

type Server struct {
	tripv1.UnimplementedTripServiceServer
	GetHandler           *get.Handler
	CreateHandler        *create.Handler
	FinishHandler        *finish.Handler
	AddPositionHandler   *addposition.Handler
	ListPositionsHandler *listpositions.Handler
}

var _ tripv1.TripServiceServer = (*Server)(nil)

func (s *Server) GetTrip(ctx context.Context, request *tripv1.GetTripRequest) (*tripv1.Trip, error) {
	return s.GetHandler.GetTrip(ctx, request)
}

func (s *Server) CreateTrip(ctx context.Context, request *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	return s.CreateHandler.CreateTrip(ctx, request)
}

func (s *Server) FinishTrip(ctx context.Context, request *tripv1.FinishTripRequest) (*tripv1.Trip, error) {
	return s.FinishHandler.FinishTrip(ctx, request)
}

func (s *Server) AddPosition(ctx context.Context, request *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	return s.AddPositionHandler.AddPosition(ctx, request)
}

func (s *Server) ListPositions(ctx context.Context, request *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	return s.ListPositionsHandler.ListPositions(ctx, request)
}
