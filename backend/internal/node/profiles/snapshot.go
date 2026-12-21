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

// ValidConfirmed covers create, rotations, block/unblock and terminal
// revocation. Block/unblock advance the generation without rotating the key.
func (v Profile) ValidConfirmed() bool {
	if v.ID == "" || v.OwnerID == "" || v.Protocol == "" || v.Version == 0 || !v.ValidRotation() {
		return false
	}
	if v.Version == 1 {
		return !v.Revoked && !v.Blocked && v.RotatedAt == 0
	}
	return !(v.Revoked && v.RotatedAt == v.Version)
}

// Rotate computes one credential change without admitting a network command.
func (v Profile) Rotate() (Profile, error) {
	if !v.ValidConfirmed() || v.Revoked || v.Blocked || v.Version == ^uint64(0) {
		return Profile{}, ErrConflict
	}
	v.Version++
	v.RotatedAt = v.Version
	return v, nil
}
