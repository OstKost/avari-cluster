package cascaderuntime

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/cascade"
)

// DomainClassifier is implemented by datapath drivers that can install
// DNS-resolved addresses into their policy classifier (AWG L3).
type DomainClassifier interface {
	SetDomainIP(ctx context.Context, ip netip.Addr, action cascade.Action, ttl time.Duration) error
}

func (g *Gate) startDNS() error {
	addr, err := net.ResolveUDPAddr("udp4", g.cfg.DNS.Listen)
	if err != nil {
		return err
	}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		return err
	}
	g.dnsConn = conn
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		buf := make([]byte, 4096)
		for {
			n, from, err := conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			query := append([]byte(nil), buf[:n]...)
			go func() {
				if resp, err := g.handleDNSQuery(query); err == nil && len(resp) > 0 {
					_, _ = conn.WriteToUDP(resp, from)
				}
			}()
		}
	}()
	return nil
}

func dnsQuestion(packet []byte) (string, int, bool) {
	if len(packet) < 12 || binary.BigEndian.Uint16(packet[4:6]) != 1 {
		return "", 0, false
	}
	offset := 12
	var labels []string
	for {
		if offset >= len(packet) {
			return "", 0, false
		}
		l := int(packet[offset])
		offset++
		if l == 0 {
			break
		}
		if l > 63 || offset+l > len(packet) {
			return "", 0, false
		}
		labels = append(labels, string(packet[offset:offset+l]))
		offset += l
	}
	if offset+4 > len(packet) {
		return "", 0, false
	}
	qtype := int(binary.BigEndian.Uint16(packet[offset : offset+2]))
	offset += 4
	return strings.ToLower(strings.Join(labels, ".")), qtype, true
}

func dnsAnswersA(packet []byte) ([]netip.Addr, time.Duration) {
	if len(packet) < 12 {
		return nil, 0
	}
	qd := int(binary.BigEndian.Uint16(packet[4:6]))
	an := int(binary.BigEndian.Uint16(packet[6:8]))
	offset := 12
	for i := 0; i < qd; i++ {
		for {
			if offset >= len(packet) {
				return nil, 0
			}
			l := int(packet[offset])
			offset++
			if l == 0 {
				break
			}
			offset += l
		}
		offset += 4
	}
	var out []netip.Addr
	var minTTL uint32
	for i := 0; i < an && offset+12 <= len(packet); i++ {
		offset += 1 // name: compressed pointer or label handled below
		if offset >= len(packet) {
			break
		}
		// Handle common 0xC0 compressed pointer: one extra byte.
		if offset < len(packet) && packet[offset-1]&0xC0 == 0xC0 {
			offset++
		}
		if offset+10 > len(packet) {
			break
		}
		typ := binary.BigEndian.Uint16(packet[offset : offset+2])
		class := binary.BigEndian.Uint16(packet[offset+2 : offset+4])
		ttl := binary.BigEndian.Uint32(packet[offset+4 : offset+8])
		rdlen := int(binary.BigEndian.Uint16(packet[offset+8 : offset+10]))
		offset += 10
		if offset+rdlen > len(packet) {
			break
		}
		if typ == 1 && class == 1 && rdlen == 4 {
			out = append(out, netip.AddrFrom4([4]byte{packet[offset], packet[offset+1], packet[offset+2], packet[offset+3]}))
			if minTTL == 0 || ttl < minTTL {
				minTTL = ttl
			}
		}
		offset += rdlen
	}
	if minTTL == 0 {
		minTTL = 60
	}
	return out, time.Duration(minTTL) * time.Second
}

func (g *Gate) handleDNSQuery(query []byte) ([]byte, error) {
	qname, qtype, ok := dnsQuestion(query)
	if !ok || qtype != 1 {
		return nil, errors.New("unsupported DNS query")
	}
	action := g.Route(qname, 53, "udp")
	upstream := g.cfg.DNS.DirectUpstream
	if action == cascade.Cascade {
		upstream = g.cfg.DNS.CascadeUpstream
	}
	host, portText, err := net.SplitHostPort(upstream)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return nil, ErrInvalidConfig
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var response []byte
	if action == cascade.Cascade && (g.cfg.Protocol == "hy2" || g.cfg.Protocol == "mieru") {
		conn, err := g.DialExitUDP(ctx, host, uint16(port))
		if err != nil {
			return nil, err
		}
		defer conn.Close()
		if _, err := conn.WriteTo(query, upstream); err != nil {
			return nil, err
		}
		buf := make([]byte, 4096)
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			return nil, err
		}
		response = append([]byte(nil), buf[:n]...)
	} else {
		d := net.Dialer{Timeout: 2 * time.Second}
		if action == cascade.Cascade && g.cfg.Protocol == "awg" {
			exit, err := g.activeExitConfig()
			if err != nil {
				return nil, err
			}
			d.Control = bindToDevice(exit.Interface, exit.ProbeMark)
		}
		conn, err := d.DialContext(ctx, "udp4", upstream)
		if err != nil {
			return nil, err
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		if _, err := conn.Write(query); err != nil {
			return nil, err
		}
		buf := make([]byte, 4096)
		n, err := conn.Read(buf)
		if err != nil {
			return nil, err
		}
		response = append([]byte(nil), buf[:n]...)
	}
	if classifier, ok := g.driver.(DomainClassifier); ok {
		ips, ttl := dnsAnswersA(response)
		if ttl <= 0 {
			ttl = 60 * time.Second
		}
		for _, ip := range ips {
			_ = classifier.SetDomainIP(ctx, ip, action, ttl)
		}
	}
	return response, nil
}
