package profiles

type SnapshotRow struct {
	Sequence int64
	Profile  Profile
}
type Snapshot struct {
	Owner       string
	After, Head int64
	Rows        []SnapshotRow
}

func (p Snapshot) Valid(limit int) bool {
	if p.Owner == "" || len(p.Owner) > 128 || p.After < 0 || p.Head < p.After || limit < 1 || limit > 16 || len(p.Rows) > limit {
		return false
	}
	cursor := p.After
	seen := map[string]bool{}
	for _, row := range p.Rows {
		v := row.Profile
		if !v.ValidConfirmed() || row.Sequence <= cursor || row.Sequence > p.Head || v.OwnerID != p.Owner || v.ID == "" || len(v.ID) > 128 || seen[v.ID] || v.Protocol == "" || len(v.Protocol) > 128 || v.Version == 0 {
			return false
		}
		seen[v.ID] = true
		cursor = row.Sequence
	}
	return cursor == p.Head || len(p.Rows) == limit
}

// ValidConfirmed covers the currently supported create/revoke lifecycle.
func (v Profile) ValidConfirmed() bool {
	return v.RotatedAt == 0 && v.ID != "" && v.OwnerID != "" && v.Protocol != "" && ((v.Version == 1 && !v.Revoked) || (v.Version == 2 && v.Revoked))
}
