// Package trustgrpc transports authority-signed trust events between nodes.
package trustgrpc

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"

	clusterv1 "github.com/OstKost/avari-cluster/backend/gen/cluster/v1"
	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/ownerresult"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

const MaxPageSize = 16
const maxMessageBytes = 2 << 20

type PeerAuthorizer interface {
	// PeerID checks current membership and resolves the authenticated node ID.
	PeerID(context.Context, *x509.Certificate) (string, error)
}

type ResultPublisher interface {
	Get(context.Context, string) (string, error)
}

type server struct {
	clusterv1.UnimplementedTrustReplicationServer
	clusterv1.UnimplementedCommandReplicationServer
	source     trust.EventSource
	pending    commands.PendingSource
	results    ResultPublisher
	authorizer PeerAuthorizer
}

// NewServer refuses configurations without client certificate verification and
// an independent membership check. Callers must serve it on the management plane.
func NewServer(config *tls.Config, source trust.EventSource, pending commands.PendingSource, results ResultPublisher, authorizer PeerAuthorizer) (*grpc.Server, error) {
	if config == nil || config.MinVersion < tls.VersionTLS13 || config.ClientAuth != tls.RequireAndVerifyClientCert || config.ClientCAs == nil || len(config.Certificates) == 0 || config.GetConfigForClient != nil || source == nil || pending == nil || results == nil || authorizer == nil {
		return nil, errors.New("mutual TLS and peer authorizer are required")
	}
	s := grpc.NewServer(grpc.Creds(credentials.NewTLS(config.Clone())), grpc.MaxRecvMsgSize(maxMessageBytes), grpc.MaxSendMsgSize(maxMessageBytes))
	handler := &server{source: source, pending: pending, results: results, authorizer: authorizer}
	clusterv1.RegisterTrustReplicationServer(s, handler)
	clusterv1.RegisterCommandReplicationServer(s, handler)
	return s, nil
}

func (s *server) GetOwnerResult(ctx context.Context, req *clusterv1.GetOwnerResultRequest) (*clusterv1.GetOwnerResultResponse, error) {
	if _, err := s.authorizedPeer(ctx); err != nil {
		return nil, err
	}
	if req == nil || len(req.OperationId) == 0 || len(req.OperationId) > 128 {
		return nil, status.Error(codes.InvalidArgument, "invalid operation ID")
	}
	token, err := s.results.Get(ctx, req.OperationId)
	if errors.Is(err, profiles.ErrNotFound) {
		return nil, status.Error(codes.NotFound, "owner result not found")
	}
	if err != nil || len(token) == 0 || len(token) > 65536 {
		return nil, status.Error(codes.Internal, "owner result unavailable")
	}
	return &clusterv1.GetOwnerResultResponse{SignedResult: token}, nil
}

func (s *server) ListGrantEvents(ctx context.Context, req *clusterv1.ListGrantEventsRequest) (*clusterv1.ListGrantEventsResponse, error) {
	_, err := s.authorizedPeer(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.After < 0 || req.Limit < 1 || req.Limit > MaxPageSize {
		return nil, status.Error(codes.InvalidArgument, "invalid event page")
	}
	events, err := s.source.ListSignedEvents(ctx, req.After, int(req.Limit))
	if err != nil {
		return nil, status.Error(codes.Internal, "event source unavailable")
	}
	if len(events) > int(req.Limit) {
		return nil, status.Error(codes.Internal, "invalid event page")
	}
	response := &clusterv1.ListGrantEventsResponse{}
	cursor := req.After
	for _, event := range events {
		if event.Cursor <= cursor || len(event.Envelope) == 0 || len(event.Envelope) > 65536 {
			return nil, status.Error(codes.Internal, "invalid event page")
		}
		response.Events = append(response.Events, &clusterv1.GrantEvent{Cursor: event.Cursor, SignedEvent: event.Envelope})
		cursor = event.Cursor
	}
	return response, nil
}

func (s *server) authorizedPeer(ctx context.Context) (string, error) {
	p, ok := peer.FromContext(ctx)
	if !ok {
		return "", status.Error(codes.Unauthenticated, "peer unavailable")
	}
	info, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok || len(info.State.VerifiedChains) == 0 || len(info.State.PeerCertificates) == 0 {
		return "", status.Error(codes.Unauthenticated, "verified peer certificate required")
	}
	id, err := s.authorizer.PeerID(ctx, info.State.PeerCertificates[0])
	if err != nil || id == "" {
		return "", status.Error(codes.PermissionDenied, "peer not authorized")
	}
	return id, nil
}

func (s *server) ListPendingCommands(ctx context.Context, req *clusterv1.ListPendingCommandsRequest) (*clusterv1.ListPendingCommandsResponse, error) {
	owner, err := s.authorizedPeer(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.After < 0 || req.Limit < 1 || req.Limit > MaxPageSize {
		return nil, status.Error(codes.InvalidArgument, "invalid command page")
	}
	items, err := s.pending.ListPending(ctx, owner, req.After, int(req.Limit))
	if err != nil || len(items) > int(req.Limit) {
		return nil, status.Error(codes.Internal, "command source unavailable")
	}
	result := &clusterv1.ListPendingCommandsResponse{}
	cursor := req.After
	for _, item := range items {
		cmd := item.Command
		if item.Cursor <= cursor || cmd.OwnerID != owner || cmd.Validate() != nil || len(item.Envelope) == 0 || len(item.Envelope) > 65536 {
			return nil, status.Error(codes.Internal, "invalid command page")
		}
		result.Commands = append(result.Commands, &clusterv1.PendingCommand{Cursor: item.Cursor, OperationId: cmd.OperationID, ProfileId: cmd.ProfileID, OwnerId: cmd.OwnerID, Protocol: cmd.Protocol, ExpectedVersion: cmd.ExpectedVersion, Kind: string(cmd.Kind), SignedEnvelope: item.Envelope, Name: cmd.Name, Route: cmd.Route, UserId: cmd.UserID, ServerId: cmd.ServerID})
		cursor = item.Cursor
	}
	return result, nil
}

type Client struct {
	conn       *grpc.ClientConn
	client     clusterv1.TrustReplicationClient
	commands   clusterv1.CommandReplicationClient
	peerID     string
	authorizer PeerAuthorizer
}

// NewClient requires a client certificate, CA pool and verified server name.
func NewClient(address string, config *tls.Config, peerID string, authorizer PeerAuthorizer) (*Client, error) {
	if _, _, err := net.SplitHostPort(address); err != nil {
		return nil, fmt.Errorf("invalid peer address: %w", err)
	}
	if config == nil || config.MinVersion < tls.VersionTLS13 || config.InsecureSkipVerify || config.ServerName == "" || config.RootCAs == nil || len(config.Certificates) == 0 || peerID == "" || authorizer == nil {
		return nil, errors.New("verified mutual TLS configuration required")
	}
	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(credentials.NewTLS(config.Clone())), grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(maxMessageBytes), grpc.MaxCallSendMsgSize(maxMessageBytes)))
	if err != nil {
		return nil, err
	}
	return &Client{conn: conn, client: clusterv1.NewTrustReplicationClient(conn), commands: clusterv1.NewCommandReplicationClient(conn), peerID: peerID, authorizer: authorizer}, nil
}

func (c *Client) Close() error { return c.conn.Close() }

func (c *Client) ListSignedEvents(ctx context.Context, after int64, limit int) ([]trust.SignedEvent, error) {
	if after < 0 || limit < 1 || limit > MaxPageSize {
		return nil, errors.New("invalid event page")
	}
	var remote peer.Peer
	response, err := c.client.ListGrantEvents(ctx, &clusterv1.ListGrantEventsRequest{After: after, Limit: uint32(limit)}, grpc.Peer(&remote))
	if err != nil {
		return nil, err
	}
	if err := c.checkPeer(ctx, &remote); err != nil {
		return nil, err
	}
	if len(response.Events) > limit {
		return nil, errors.New("peer exceeded event page limit")
	}
	events := make([]trust.SignedEvent, 0, len(response.Events))
	cursor := after
	for _, event := range response.Events {
		if event == nil || event.Cursor <= cursor || len(event.SignedEvent) == 0 || len(event.SignedEvent) > 65536 {
			return nil, errors.New("invalid event page from peer")
		}
		events = append(events, trust.SignedEvent{Cursor: event.Cursor, Envelope: event.SignedEvent})
		cursor = event.Cursor
	}
	return events, nil
}

func (c *Client) checkPeer(ctx context.Context, remote *peer.Peer) error {
	info, ok := remote.AuthInfo.(credentials.TLSInfo)
	if !ok || len(info.State.VerifiedChains) == 0 || len(info.State.PeerCertificates) == 0 {
		return status.Error(codes.Unauthenticated, "verified server certificate required")
	}
	id, err := c.authorizer.PeerID(ctx, info.State.PeerCertificates[0])
	if err != nil || id != c.peerID {
		return status.Error(codes.PermissionDenied, "server not authorized")
	}
	return nil
}

// ListPending implements commands.PendingSource. The server derives owner from
// the authenticated peer and the client independently checks returned owners.
func (c *Client) ListPending(ctx context.Context, owner string, after int64, limit int) ([]commands.PendingCommand, error) {
	if owner == "" || after < 0 || limit < 1 || limit > MaxPageSize {
		return nil, errors.New("invalid command page")
	}
	var remote peer.Peer
	response, err := c.commands.ListPendingCommands(ctx, &clusterv1.ListPendingCommandsRequest{After: after, Limit: uint32(limit)}, grpc.Peer(&remote))
	if err != nil {
		return nil, err
	}
	if err := c.checkPeer(ctx, &remote); err != nil {
		return nil, err
	}
	if len(response.Commands) > limit {
		return nil, errors.New("peer exceeded command page limit")
	}
	result := make([]commands.PendingCommand, 0, len(response.Commands))
	cursor := after
	for _, item := range response.Commands {
		if item == nil {
			return nil, errors.New("invalid command page")
		}
		cmd := profiles.Command{OperationID: item.OperationId, ProfileID: item.ProfileId, OwnerID: item.OwnerId, Protocol: item.Protocol, ExpectedVersion: item.ExpectedVersion, Kind: profiles.Kind(item.Kind), Name: item.Name, Route: item.Route, UserID: item.UserId, ServerID: item.ServerId}
		if item.Cursor <= cursor || cmd.OwnerID != owner || cmd.Validate() != nil || len(item.SignedEnvelope) == 0 || len(item.SignedEnvelope) > 65536 {
			return nil, errors.New("invalid command page")
		}
		result = append(result, commands.PendingCommand{Cursor: item.Cursor, Command: cmd, Envelope: item.SignedEnvelope})
		cursor = item.Cursor
	}
	return result, nil
}

// GetOwnerResult retrieves a signed result from the expected, authorized peer.
// The caller must still verify the Owner's result signature independently.
func (c *Client) GetOwnerResult(ctx context.Context, owner, operationID string) (string, error) {
	if owner != c.peerID || operationID == "" || len(operationID) > 128 {
		return "", errors.New("invalid owner result request")
	}
	var remote peer.Peer
	response, err := c.commands.GetOwnerResult(ctx, &clusterv1.GetOwnerResultRequest{OperationId: operationID}, grpc.Peer(&remote))
	if err != nil {
		if status.Code(err) == codes.NotFound {
			// A negative Owner response is meaningful only from a current member.
			if peerErr := c.checkPeer(ctx, &remote); peerErr != nil {
				return "", peerErr
			}
			return "", ownerresult.ErrNotReady
		}
		return "", err
	}
	if err := c.checkPeer(ctx, &remote); err != nil {
		return "", err
	}
	if len(response.SignedResult) == 0 || len(response.SignedResult) > 65536 {
		return "", errors.New("invalid owner result")
	}
	return response.SignedResult, nil
}
func (s *server) GetSnapshot(ctx context.Context, req *clusterv1.SnapshotRequest) (*clusterv1.SnapshotResponse, error) {
	if _, e := s.authorizedPeer(ctx); e != nil {
		return nil, e
	}
	if req == nil || req.After < 0 || req.Limit < 1 || req.Limit > MaxPageSize {
		return nil, status.Error(codes.InvalidArgument, "invalid page")
	}
	publisher, ok := s.results.(ownerresult.SnapshotClient)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "snapshot unavailable")
	}
	token, e := publisher.GetSnapshot(ctx, req.After, int(req.Limit))
	if e != nil || len(token) == 0 || len(token) > 65536 {
		return nil, status.Error(codes.Internal, "snapshot unavailable")
	}
	return &clusterv1.SnapshotResponse{SignedPage: token}, nil
}

func (c *Client) GetSnapshot(ctx context.Context, after int64, limit int) (string, error) {
	if after < 0 || limit < 1 || limit > MaxPageSize {
		return "", ownerresult.ErrInvalidResult
	}
	var remote peer.Peer
	res, e := c.commands.GetSnapshot(ctx, &clusterv1.SnapshotRequest{After: after, Limit: uint32(limit)}, grpc.Peer(&remote))
	if e != nil {
		return "", e
	}
	if e = c.checkPeer(ctx, &remote); e != nil {
		return "", e
	}
	if res == nil || len(res.SignedPage) == 0 || len(res.SignedPage) > 65536 {
		return "", ownerresult.ErrInvalidResult
	}
	return res.SignedPage, nil
}
