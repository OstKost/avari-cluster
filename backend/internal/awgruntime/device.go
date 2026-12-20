// Package awgruntime manages peers on one dedicated, preconfigured AWG interface.
package awgruntime

import (
	"context"
	"encoding/base64"
	"errors"
	"net/netip"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var ErrDevice = errors.New("AWG interface observation or mutation failed")

type Device interface {
	Peers(context.Context) (map[string]string, error)
	Set(context.Context, string, string) error
}
type CLI struct{ Binary, Interface, ServerPublic string }

var name = regexp.MustCompile("^[A-Za-z0-9_]{1,15}$")

func validKey(key string) bool {
	b, e := base64.StdEncoding.DecodeString(key)
	return e == nil && len(b) == 32 && base64.StdEncoding.EncodeToString(b) == key
}
func (c CLI) run(ctx context.Context, args ...string) (string, error) {
	if !filepath.IsAbs(c.Binary) || !name.MatchString(c.Interface) || !validKey(c.ServerPublic) {
		return "", ErrDevice
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.Binary, args...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C"}
	raw, e := cmd.Output()
	if e != nil {
		return "", ErrDevice
	}
	return strings.TrimSpace(string(raw)), nil
}
func (c CLI) Peers(ctx context.Context) (map[string]string, error) {
	key, e := c.run(ctx, "show", c.Interface, "public-key")
	if e != nil || key != c.ServerPublic {
		return nil, ErrDevice
	}
	output, e := c.run(ctx, "show", c.Interface, "allowed-ips")
	if e != nil {
		return nil, e
	}
	peers := map[string]string{}
	if output == "" {
		return peers, nil
	}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || !validKey(fields[0]) {
			return nil, ErrDevice
		}
		p, e := netip.ParsePrefix(fields[1])
		if e != nil || !p.Addr().Is4() || p.Bits() != 32 {
			return nil, ErrDevice
		}
		peers[fields[0]] = p.String()
	}
	return peers, nil
}
func (c CLI) Set(ctx context.Context, key, addr string) error {
	if !validKey(key) {
		return ErrDevice
	}
	args := []string{"set", c.Interface, "peer", key}
	if addr == "" {
		args = append(args, "remove")
	} else {
		p, e := netip.ParsePrefix(addr)
		if e != nil || !p.Addr().Is4() || p.Bits() != 32 {
			return ErrDevice
		}
		args = append(args, "allowed-ips", addr)
	}
	_, err := c.run(ctx, args...)
	return err
}
