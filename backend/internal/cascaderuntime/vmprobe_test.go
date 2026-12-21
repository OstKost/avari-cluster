package cascaderuntime

import (
	"bufio"
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	hyclient "github.com/apernet/hysteria/core/v2/client"
	mieruclient "github.com/enfein/mieru/v3/apis/client"
	api "github.com/enfein/mieru/v3/apis/common"
	"github.com/enfein/mieru/v3/apis/model"
	pb "github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestCascadeProbe(t *testing.T) {
	if os.Getenv("AVARI_CASCADE_PROTO") == "" {
		t.Skip("guest only")
	}
	proto := os.Getenv("AVARI_CASCADE_PROTO")
	configFile := os.Getenv("AVARI_CASCADE_CONFIG")
	target := os.Getenv("AVARI_CASCADE_TARGET")
	expect := strings.TrimSpace(os.Getenv("AVARI_CASCADE_EXPECT"))
	useUDP := os.Getenv("AVARI_CASCADE_UDP") == "1"
	host, portText, err := net.SplitHostPort(target)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		t.Fatal("invalid target port")
	}
	raw, err := os.ReadFile(configFile)
	if err != nil {
		t.Fatal(err)
	}
	var got string
	switch proto {
	case "hy2":
		var cfg struct {
			Server, Auth string
			TLS          struct{ SNI string }
		}
		if err := json.Unmarshal(raw, &cfg); err != nil || cfg.Server == "" || cfg.Auth == "" {
			t.Fatalf("invalid hy2 export: %v", err)
		}
		roots := x509.NewCertPool()
		ca, err := os.ReadFile(os.Getenv("AVARI_CASCADE_CA"))
		if err != nil || !roots.AppendCertsFromPEM(ca) {
			t.Fatal("missing hy2 CA")
		}
		addr, err := net.ResolveUDPAddr("udp4", cfg.Server)
		if err != nil {
			t.Fatal(err)
		}
		cl, _, err := hyclient.NewClient(&hyclient.Config{Auth: cfg.Auth, ServerAddr: addr, TLSConfig: hyclient.TLSConfig{ServerName: cfg.TLS.SNI, RootCAs: roots}})
		if err != nil {
			t.Fatalf("hy2 client: %v", err)
		}
		defer cl.Close()
		if useUDP {
			uc, err := cl.UDP()
			if err != nil {
				t.Fatal(err)
			}
			defer uc.Close()
			if err := uc.Send([]byte("probe"), target); err != nil {
				t.Fatal(err)
			}
			data, _, err := uc.Receive()
			if err != nil {
				t.Fatal(err)
			}
			got = strings.TrimSpace(string(data))
		} else {
			conn, err := cl.TCP(target)
			if err != nil {
				t.Fatal(err)
			}
			got = httpBody(t, conn, host)
		}
	case "mieru":
		var profile pb.ClientProfile
		if err := protojson.Unmarshal(raw, &profile); err != nil {
			t.Fatalf("invalid mieru export: %v", err)
		}
		cl := mieruclient.NewClient()
		if err := cl.Store(&mieruclient.ClientConfig{Profile: &profile}); err != nil {
			t.Fatal(err)
		}
		if err := cl.Start(); err != nil {
			t.Fatal(err)
		}
		defer cl.Stop()
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if useUDP {
			var spec model.AddrSpec
			spec.IP = net.ParseIP(host)
			spec.FQDN = host
			spec.Port = port
			if spec.IP == nil {
				spec.IP = nil
			}
			conn, err := cl.DialContext(ctx, &model.NetAddrSpec{Net: "udp", AddrSpec: spec})
			if err != nil {
				t.Fatal(err)
			}
			pc := api.NewUDPAssociateWrapper(api.NewPacketOverStreamTunnel(conn))
			defer pc.Close()
			udp, err := net.ResolveUDPAddr("udp", target)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := pc.WriteTo([]byte("probe"), udp); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 512)
			n, _, err := pc.ReadFrom(buf)
			if err != nil {
				t.Fatal(err)
			}
			got = strings.TrimSpace(string(buf[:n]))
		} else {
			var spec model.AddrSpec
			if ip := net.ParseIP(host); ip != nil {
				spec.IP = ip
			} else {
				spec.FQDN = host
			}
			spec.Port = port
			conn, err := cl.DialContext(ctx, &model.NetAddrSpec{Net: "tcp", AddrSpec: spec})
			if err != nil {
				t.Fatal(err)
			}
			got = httpBody(t, conn, host)
		}
	default:
		t.Fatalf("unknown protocol %q", proto)
	}
	if got != expect {
		t.Fatalf("target %s: got %q want %q", target, got, expect)
	}
	fmt.Printf("PROBE %s %s -> %s\n", proto, target, got)
}

func httpBody(t *testing.T, conn net.Conn, host string) string {
	t.Helper()
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := fmt.Fprintf(conn, "GET / HTTP/1.0\r\nHost: %s\r\n\r\n", host); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("HTTP status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}
