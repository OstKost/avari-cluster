package usage

import (
	"context"
	"database/sql"
	"errors"

	clusterv1 "github.com/OstKost/avari-cluster/backend/gen/cluster/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type GRPCServer struct {
	clusterv1.UnimplementedUsageAccountingServiceServer
	service *Service
}

func NewGRPCServer(service *Service) (*GRPCServer, error) {
	if service == nil {
		return nil, ErrInvalid
	}
	return &GRPCServer{service: service}, nil
}

func RegisterGRPC(reg grpc.ServiceRegistrar, server *GRPCServer) {
	clusterv1.RegisterUsageAccountingServiceServer(reg, server)
}

func (s *GRPCServer) IngestSamples(ctx context.Context, req *clusterv1.IngestSamplesRequest) (*clusterv1.IngestSamplesResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request required")
	}
	samples := make([]Sample, 0, len(req.Samples))
	for _, in := range req.Samples {
		if in == nil {
			continue
		}
		samples = append(samples, Sample{
			SampleID: in.SampleId, NodeID: in.NodeId, ServerID: in.ServerId, AccountID: in.AccountId,
			ProfileID: in.ProfileId, CredentialID: in.CredentialId, CredentialGeneration: in.CredentialGeneration,
			Protocol: Protocol(in.Protocol), CounterEpoch: in.CounterEpoch, Seq: in.Seq,
			IntervalStart: in.IntervalStart, IntervalEnd: in.IntervalEnd, RxBytes: in.RxBytes,
			TxBytes: in.TxBytes, ReceivedAt: in.ReceivedAt,
		})
	}
	result, err := s.service.store.IngestBatch(ctx, req.NodeId, req.BatchId, samples)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "ingest samples: %v", err)
	}
	resp := &clusterv1.IngestSamplesResponse{AcceptedIds: result.Accepted}
	for _, r := range result.Rejected {
		resp.Rejected = append(resp.Rejected, &clusterv1.RejectedSample{SampleId: r.SampleID, Code: r.Code})
	}
	return resp, nil
}

func (s *GRPCServer) GetPeriodSummary(ctx context.Context, req *clusterv1.GetPeriodSummaryRequest) (*clusterv1.GetPeriodSummaryResponse, error) {
	if req == nil || req.PeriodId == "" {
		return nil, status.Error(codes.InvalidArgument, "period_id required")
	}
	resp := &clusterv1.GetPeriodSummaryResponse{PeriodId: req.PeriodId, State: string(StateUnknown)}
	summary, err := s.service.store.PeriodSummary(ctx, req.PeriodId)
	if err == nil {
		resp.State, resp.SourceVersion = string(summary.State), summary.SourceVersion
		resp.GeneratedAt = summary.ComputedAt
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, status.Errorf(codes.Internal, "period summary: %v", err)
	}
	rows, err := s.service.store.Aggregates(ctx, req.PeriodId, req.AccountId)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "aggregates: %v", err)
	}
	for _, row := range rows {
		resp.Rows = append(resp.Rows, &clusterv1.UsageAggregateRow{
			PeriodId: row.PeriodID, AccountId: row.AccountID, ProfileId: row.ProfileID,
			ServerId: row.ServerID, Protocol: string(row.Protocol), TrafficBytesRx: row.TrafficRx,
			TrafficBytesTx: row.TrafficTx, ActiveSeconds: row.ActiveSeconds, UpdateVersion: row.UpdateVersion,
		})
	}
	return resp, nil
}

// PeriodStateFreshness is a helper for callers that want the period state and
// version with a missing row treated as unknown.
func (s *Service) PeriodState(ctx context.Context, periodID string) (PeriodState, int64, error) {
	summary, err := s.store.PeriodSummary(ctx, periodID)
	if errors.Is(err, sql.ErrNoRows) {
		return StateUnknown, 0, nil
	}
	if err != nil {
		return StateUnknown, 0, err
	}
	return summary.State, summary.Version, nil
}
