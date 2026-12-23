// Package awgruntime manages peers on one dedicated, preconfigured AWG interface.
package awgruntime

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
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

// SetDirectPeers atomically replaces the AWG Direct source set. Only traffic
// arriving from the client-facing AWG interface is exempted from the cascade
// mark; host output and other interfaces are never touched.
func (c CLI) SetDirectPeers(ctx context.Context, addrs []string) error {
	if !filepath.IsAbs(c.Binary) || !name.MatchString(c.Interface) {
		return ErrDevice
	}
	seen := map[string]bool{}
	clean := make([]string, 0, len(addrs))
	for _, raw := range addrs {
		addr, err := netip.ParseAddr(strings.TrimSpace(raw))
		if err != nil || !addr.Is4() || seen[addr.String()] {
			return ErrDevice
		}
		seen[addr.String()] = true
		clean = append(clean, addr.String())
	}
	var script strings.Builder
	script.WriteString("table inet avari_awg_direct {}\n")
	script.WriteString("delete table inet avari_awg_direct\n")
	script.WriteString("table inet avari_awg_direct {\n")
	script.WriteString(" set direct_peers_v4 { type ipv4_addr; }\n")
	script.WriteString(" chain prerouting {\n")
	script.WriteString("  type filter hook prerouting priority -140; policy accept;\n")
	script.WriteString("  iifname \"" + c.Interface + "\" ip saddr @direct_peers_v4 meta mark set 0 return\n")
	script.WriteString(" }\n}\n")
	for start := 0; start < len(clean); start += 200 {
		end := start + 200
		if end > len(clean) {
			end = len(clean)
		}
		script.WriteString("add element inet avari_awg_direct direct_peers_v4 { ")
		script.WriteString(strings.Join(clean[start:end], ", "))
		script.WriteString(" }\n")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C"}
	cmd.Stdin = strings.NewReader(script.String())
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: %s", ErrDevice, strings.TrimSpace(out.String()))
	}
	return nil
}
