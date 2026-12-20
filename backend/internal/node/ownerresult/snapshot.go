package ownerresult

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	jose "github.com/go-jose/go-jose/v4"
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
	data, e := json.Marshal(signedPage{p.cluster, limit, page})
	if e != nil {
		return "", e
	}
	signed, e := p.pages.Sign(data)
	if e != nil {
		return "", e
	}
	return signed.CompactSerialize()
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
	signed, e := jose.ParseSignedCompact(token, []jose.SignatureAlgorithm{jose.EdDSA})
	if e != nil || len(signed.Signatures) != 1 {
		return ErrInvalidResult
	}
	h := signed.Signatures[0].Protected
	if h.ExtraHeaders[jose.HeaderType] != snapshotType || len(h.ExtraHeaders) != 1 || h.KeyID != "" || h.JSONWebKey != nil || h.Nonce != "" {
		return ErrInvalidResult
	}
	key, e := r.verifier.keys.ResolveOwner(ctx, owner)
	if e != nil {
		return e
	}
	raw, e := signed.Verify(key)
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
