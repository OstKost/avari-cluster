package trustgrpc

import (
	"context"
	"crypto/ed25519"
	"errors"

	clusterv1 "github.com/OstKost/avari-cluster/backend/gen/cluster/v1"
	"github.com/OstKost/avari-cluster/backend/internal/node/catalog"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

const catalogPageLimit = catalog.PageLimit

type catalogServer struct {
	clusterv1.UnimplementedCatalogReplicationServer
	auth   *server
	source *catalog.Catalog
	key    ed25519.PrivateKey
}

func RegisterCatalogReplication(rpc *grpc.Server, authorizer PeerAuthorizer, source *catalog.Catalog, key ed25519.PrivateKey) {
	clusterv1.RegisterCatalogReplicationServer(rpc, &catalogServer{auth: &server{authorizer: authorizer}, source: source, key: key})
}

func (s *catalogServer) ListIntents(ctx context.Context, req *clusterv1.ListCatalogIntentsRequest) (*clusterv1.ListCatalogIntentsResponse, error) {
	owner, err := s.auth.authorizedPeer(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetLimit() < 1 || req.GetLimit() > catalogPageLimit || len(req.GetAfter()) > 128 || req.GetThrough() < 0 {
		return nil, status.Error(codes.InvalidArgument, "invalid catalog page")
	}
	items, through, err := s.source.PendingWindow(ctx, owner, req.GetAfter(), req.GetThrough(), int(req.GetLimit()))
	if errors.Is(err, catalog.ErrEpoch) || errors.Is(err, trust.ErrUnauthorized) {
		return nil, status.Error(codes.PermissionDenied, "catalog owner unavailable")
	}
	if err != nil {
		return nil, status.Error(codes.Unavailable, "catalog page unavailable")
	}
	response := &clusterv1.ListCatalogIntentsResponse{Through: through}
	for _, item := range items {
		response.Intents = append(response.Intents, &clusterv1.CatalogIntent{OperationId: item.Operation, SignedEnvelope: item.Envelope})
	}
	return response, nil
}

func (c *Client) ListCatalogIntents(ctx context.Context, after string, through int64) ([]catalog.PendingIntent, int64, error) {
	var remote peer.Peer
	page, err := clusterv1.NewCatalogReplicationClient(c.conn).ListIntents(ctx, &clusterv1.ListCatalogIntentsRequest{After: after, Limit: catalogPageLimit, Through: through}, grpc.Peer(&remote))
	if err != nil {
		return nil, 0, err
	}
	if err := c.checkPeer(ctx, &remote); err != nil {
		return nil, 0, err
	}
	if len(page.GetIntents()) > catalogPageLimit {
		return nil, 0, errors.New("oversized catalog page")
	}
	items := make([]catalog.PendingIntent, 0, len(page.GetIntents()))
	for _, item := range page.GetIntents() {
		id, envelope := item.GetOperationId(), item.GetSignedEnvelope()
		if id <= after || len(id) > 128 || len(envelope) == 0 || len(envelope) > 65536 {
			return nil, 0, errors.New("invalid catalog page")
		}
		items = append(items, catalog.PendingIntent{Operation: id, Envelope: envelope})
		after = id
	}
	if page.GetThrough() < 0 || through != 0 && page.GetThrough() != through || len(items) > 0 && page.GetThrough() == 0 {
		return nil, 0, errors.New("invalid catalog scan bound")
	}
	return items, page.GetThrough(), nil
}

func (s *catalogServer) GetReceipt(ctx context.Context, req *clusterv1.GetOwnerResultRequest) (*clusterv1.GetOwnerResultResponse, error) {
	if _, err := s.auth.authorizedPeer(ctx); err != nil {
		return nil, err
	}
	if id := req.GetOperationId(); id == "" || len(id) > 128 {
		return nil, status.Error(codes.InvalidArgument, "invalid operation")
	}
	token, err := s.source.PublishReceipt(ctx, req.GetOperationId(), s.key)
	switch {
	case errors.Is(err, catalog.ErrNotFound):
		return nil, status.Error(codes.NotFound, "receipt unavailable")
	case errors.Is(err, catalog.ErrEpoch) || errors.Is(err, trust.ErrUnauthorized):
		return nil, status.Error(codes.PermissionDenied, "catalog owner unavailable")
	case err != nil:
		return nil, status.Error(codes.Unavailable, "receipt unavailable")
	}
	return &clusterv1.GetOwnerResultResponse{SignedResult: token}, nil
}

func (c *Client) CatalogReceipt(ctx context.Context, op string) (string, error) {
	var remote peer.Peer
	response, err := clusterv1.NewCatalogReplicationClient(c.conn).GetReceipt(ctx, &clusterv1.GetOwnerResultRequest{OperationId: op}, grpc.Peer(&remote))
	if status.Code(err) == codes.NotFound {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if err := c.checkPeer(ctx, &remote); err != nil {
		return "", err
	}
	return response.GetSignedResult(), nil
}

func (s *catalogServer) GetCatalogPage(ctx context.Context, req *clusterv1.GetCatalogPageRequest) (*clusterv1.GetCatalogPageResponse, error) {
	if _, err := s.auth.authorizedPeer(ctx); err != nil {
		return nil, err
	}
	if req.GetAfter() < 0 || req.GetHead() < 0 || req.GetLimit() < 1 || req.GetLimit() > catalogPageLimit {
		return nil, status.Error(codes.InvalidArgument, "invalid catalog page")
	}
	token, err := s.source.PublishPage(ctx, req.GetAfter(), req.GetHead(), int(req.GetLimit()), s.key)
	switch {
	case errors.Is(err, catalog.ErrInvalid):
		return nil, status.Error(codes.InvalidArgument, "invalid catalog page")
	case errors.Is(err, catalog.ErrEpoch) || errors.Is(err, trust.ErrUnauthorized):
		return nil, status.Error(codes.PermissionDenied, "catalog owner unavailable")
	case err != nil:
		return nil, status.Error(codes.Unavailable, "catalog page unavailable")
	}
	return &clusterv1.GetCatalogPageResponse{SignedPage: token}, nil
}

func (c *Client) CatalogPage(ctx context.Context, after, head int64) (string, error) {
	if after < 0 || head < 0 {
		return "", errors.New("invalid catalog page request")
	}
	var remote peer.Peer
	response, err := clusterv1.NewCatalogReplicationClient(c.conn).GetCatalogPage(ctx, &clusterv1.GetCatalogPageRequest{After: after, Head: head, Limit: catalogPageLimit}, grpc.Peer(&remote))
	if err != nil {
		return "", err
	}
	if err := c.checkPeer(ctx, &remote); err != nil {
		return "", err
	}
	token := response.GetSignedPage()
	if len(token) == 0 || len(token) > 65536 {
		return "", errors.New("invalid catalog page token")
	}
	return token, nil
}
