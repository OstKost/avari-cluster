package ownerresult

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/signing"
)

const snapshotType = "avari-confirmed-page-v1"

type SnapshotClient interface {
	GetSnapshot(context.Context, int64, int) (string, error)
}
type snapshotSink interface {
	SnapshotCursor(context.Context, string) (int64, error)
	ImportSnapshot(context.Context, profiles.Snapshot, int) error
}
type signedPage struct {
	Cluster string
	Limit   int
	Page    profiles.Snapshot
}

func (p *Publisher) GetSnapshot(ctx context.Context, after int64, limit int) (string, error) {
	source, ok := p.source.(interface {
		Snapshot(context.Context, string, int64, int) (profiles.Snapshot, error)
	})
	if !ok || after < 0 || limit < 1 || limit > 16 {
		return "", ErrInvalidResult
	}
	page, e := source.Snapshot(ctx, p.owner, after, limit)
	if e != nil {
		return "", e
	}
	if page.Owner != p.owner || page.After != after || !page.Valid(limit) {
		return "", ErrInvalidResult
	}
	return signing.Sign(p.key, snapshotType, signedPage{p.cluster, limit, page})
}
func (r *Receiver) PullSnapshot(ctx context.Context, owner string, source SnapshotClient, limit int) error {
	sink, ok := r.sink.(snapshotSink)
	if !ok || source == nil || owner == "" || limit < 1 || limit > 16 {
		return ErrInvalidResult
	}
	after, e := sink.SnapshotCursor(ctx, owner)
	if e != nil {
		return e
	}
	token, e := source.GetSnapshot(ctx, after, limit)
	if e != nil {
		return e
	}
	if len(token) == 0 || len(token) > 65536 {
		return ErrInvalidResult
	}
	key, e := r.verifier.keys.ResolveOwner(ctx, owner)
	if e != nil {
		return e
	}
	raw, e := signing.Verify(token, snapshotType, key)
	if e != nil {
		return ErrInvalidResult
	}
	var data signedPage
	if json.Unmarshal(raw, &data) != nil || data.Cluster != r.verifier.cluster || data.Limit != limit || data.Page.Owner != owner || data.Page.After != after || !data.Page.Valid(limit) {
		return ErrInvalidResult
	}
	canonical, e := json.Marshal(data)
	if e != nil || !bytes.Equal(raw, canonical) {
		return ErrInvalidResult
	}
	return sink.ImportSnapshot(ctx, data.Page, limit)
}
