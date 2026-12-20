// Package vlessruntime implements VLESS + REALITY Direct profile handling.
package vlessruntime

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Reality contains only public connection parameters shared by an inbound.
type Reality struct {
	Endpoint                netip.AddrPort
	SNI, PublicKey, ShortID string
}

var errProfile = errors.New("invalid VLESS Direct profile")
var dnsLabel = regexp.MustCompile("^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$")

func newCredential() (string, error) {
	id, err := uuid.NewRandom()
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

func (c Reality) valid() bool {
	addr := c.Endpoint.Addr().Unmap()
	if !addr.IsValid() || addr.IsUnspecified() || addr.IsMulticast() || c.Endpoint.Addr().Zone() != "" || c.Endpoint.Port() == 0 {
		return false
	}
	if _, err := netip.ParseAddr(c.SNI); err == nil || len(c.SNI) > 253 {
		return false
	}
	for _, label := range strings.Split(c.SNI, ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	key, err := base64.RawURLEncoding.Strict().DecodeString(c.PublicKey)
	if err != nil || len(key) != 32 || base64.RawURLEncoding.EncodeToString(key) != c.PublicKey || [32]byte(key) == [32]byte{} {
		return false
	}
	sid, err := hex.DecodeString(c.ShortID)
	return err == nil && len(sid) == 8 && hex.EncodeToString(sid) == c.ShortID
}

// URI returns a bearer secret for Owner export. Never log the result.
func (c Reality) URI(name, credential string) (string, error) {
	id, err := uuid.Parse(credential)
	if err != nil || id.String() != credential || id.Version() != 4 || id.Variant() != uuid.RFC4122 ||
		!c.valid() || strings.TrimSpace(name) == "" || !utf8.ValidString(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", errProfile
	}
	q := url.Values{"security": {"reality"}, "encryption": {"none"}, "pbk": {c.PublicKey}, "fp": {"chrome"}, "sni": {c.SNI}, "sid": {c.ShortID}, "flow": {"xtls-rprx-vision"}, "type": {"tcp"}}
	u := url.URL{Scheme: "vless", User: url.User(credential), Host: c.Endpoint.String(), RawQuery: q.Encode(), Fragment: name}
	return u.String(), nil
}
