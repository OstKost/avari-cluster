package httpapi

import (
	"bytes"
	"context"
	"errors"
	"image/png"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/skip2/go-qrcode"
)

const (
	// maxExportConfigBytes matches the existing Owner export size bound.
	maxExportConfigBytes = 12000
	// maxExportQRConfigBytes is the byte-mode capacity of QR level L version
	// 40. Larger configurations still export as a file without a QR code.
	maxExportQRConfigBytes = 2953
	maxExportQRPNGBytes    = 32 << 10
	exportQRImageSize      = 256
)

var (
	// ErrExportProfileNotFound is returned when a profile does not exist or is
	// owned by another user.
	ErrExportProfileNotFound = errors.New("export profile not found")
	// ErrExportProfileNotEligible is returned when a profile exists but is not
	// active/confirmed (revoked, blocked, stale or not yet applied).
	ErrExportProfileNotEligible = errors.New("export profile not eligible")
)

// ExportEligibilityStore is the storage subset required to decide whether an
// actor may export a profile. It is reused by MCP prepare and confirmation.
type ExportEligibilityStore interface {
	Profile(context.Context, string) (profiles.Profile, error)
	Confirmed(context.Context, string, string) (profiles.Profile, error)
	ProfileUserID(context.Context, string) (string, error)
}

// ResolveExportableProfile applies the same active eligibility checks as the
// Owner export endpoint: the profile must exist in desired state, be owned by
// the node and actor, be confirmed and match the confirmed snapshot, and be
// neither revoked nor blocked. Foreign and missing profiles are
// indistinguishable.
func ResolveExportableProfile(ctx context.Context, store ExportEligibilityStore, owner, actorID, profileID string) (profiles.Profile, error) {
	if store == nil || owner == "" || actorID == "" || len(actorID) > 128 || !validID(profileID) {
		return profiles.Profile{}, ErrExportProfileNotEligible
	}
	desired, err := store.Profile(ctx, profileID)
	if errors.Is(err, profiles.ErrNotFound) {
		return profiles.Profile{}, ErrExportProfileNotFound
	}
	if err != nil {
		return profiles.Profile{}, err
	}
	if desired.ID != profileID || desired.OwnerID != owner || !desired.ValidConfirmed() || desired.Revoked || desired.Blocked {
		return profiles.Profile{}, ErrExportProfileNotEligible
	}
	userID, err := store.ProfileUserID(ctx, profileID)
	if err != nil {
		return profiles.Profile{}, err
	}
	if userID == "" || userID != actorID {
		return profiles.Profile{}, ErrExportProfileNotFound
	}
	confirmed, err := store.Confirmed(ctx, owner, profileID)
	if errors.Is(err, profiles.ErrNotFound) {
		return profiles.Profile{}, ErrExportProfileNotEligible
	}
	if err != nil {
		return profiles.Profile{}, err
	}
	if confirmed != desired {
		return profiles.Profile{}, ErrExportProfileNotEligible
	}
	return desired, nil
}

// generateExportQRPNG renders the exact configuration bytes as a PNG QR code.
// Oversized or unencodable configurations return ok=false without failing the
// file export.
func generateExportQRPNG(config []byte) ([]byte, bool) {
	if len(config) == 0 || len(config) > maxExportQRConfigBytes {
		return nil, false
	}
	qr, err := qrcode.New(string(config), qrcode.Low)
	if err != nil || qr == nil {
		return nil, false
	}
	img := qr.Image(exportQRImageSize)
	if img == nil {
		return nil, false
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, false
	}
	out := buf.Bytes()
	if len(out) == 0 || len(out) > maxExportQRPNGBytes {
		return nil, false
	}
	return out, true
}
