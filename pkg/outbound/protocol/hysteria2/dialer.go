package hysteria2

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/LostAttractor/kaguya/pkg/outbound/netproxy"
	"github.com/LostAttractor/kaguya/pkg/outbound/protocol"
	"github.com/LostAttractor/kaguya/pkg/outbound/protocol/hysteria2/client"
	"github.com/LostAttractor/kaguya/pkg/outbound/protocol/hysteria2/udphop"
)

func init() {
	protocol.RegisterLayer("hysteria2", func(parent netproxy.Dialer, header protocol.Header) (netproxy.Layer, error) {
		dialer, err := NewDialer(parent, header)
		if err != nil {
			return netproxy.Layer{}, err
		}
		return netproxy.Layer{
			Data:      dialer,
			Sessions:  []netproxy.Session{dialer},
			Resources: []io.Closer{dialer},
		}, nil
	})
}

// Why Metadata?
type Dialer struct {
	*client.Client
}

type Feature1 struct {
	BandwidthConfig client.BandwidthConfig
	UDPHopInterval  time.Duration
}

func NewDialer(nextDialer netproxy.Dialer, header protocol.Header) (*Dialer, error) {
	host, port, err := parseServerAddrString(header.ProxyAddress)
	if err != nil {
		return nil, err
	}
	config := &client.Config{
		TLSConfig: tls.Config{
			ServerName:            header.TlsConfig.ServerName,
			InsecureSkipVerify:    header.TlsConfig.InsecureSkipVerify,
			VerifyPeerCertificate: header.TlsConfig.VerifyPeerCertificate,
			RootCAs:               header.TlsConfig.RootCAs,
			KeyLogWriter:          header.TlsConfig.KeyLogWriter,
		},
		Auth:       header.User,
		FastOpen:   true,
		NextDialer: nextDialer,
	}

	if header.SNI == "" {
		config.TLSConfig.ServerName = host
	}
	if header.Password != "" {
		config.Auth = header.User + ":" + header.Password
	}
	if feature := header.Feature1; feature != nil {
		f, ok := feature.(*Feature1)
		if !ok || f == nil {
			return nil, fmt.Errorf("invalid hysteria2 feature config: %T", feature)
		}
		config.BandwidthConfig = f.BandwidthConfig
		config.UDPHopInterval = f.UDPHopInterval
	}

	if isPortHoppingPort(port) {
		ports := udphop.ParsePortUnion(port)
		if ports == nil {
			return nil, udphop.InvalidPortError{PortStr: port}
		}
		portList := ports.Ports()
		config.ResolveAddr = func(ctx context.Context) (net.Addr, error) {
			addr, err := netproxy.ResolveUDPAddr(ctx, nextDialer, net.JoinHostPort(host, "0"))
			if err != nil {
				return nil, err
			}
			return &udphop.UDPHopAddr{IP: addr.IP, Zone: addr.Zone, Ports: portList, PortStr: port}, nil
		}
	} else {
		if p, err := strconv.ParseUint(port, 10, 16); err != nil || p == 0 {
			return nil, udphop.InvalidPortError{PortStr: port}
		}
		config.ResolveAddr = func(ctx context.Context) (net.Addr, error) {
			return netproxy.ResolveUDPAddr(ctx, nextDialer, net.JoinHostPort(host, port))
		}
	}

	client, err := client.NewClient(config)
	if err != nil {
		return nil, err
	}

	return &Dialer{
		Client: client,
	}, nil
}

// parseServerAddrString parses server address string.
// Server address can be in either "host:port" or "host" format (in which case we assume port 443).
func parseServerAddrString(addrStr string) (host, port string, err error) {
	h, p, err := net.SplitHostPort(addrStr)
	if err == nil {
		if h == "" {
			return "", "", fmt.Errorf("invalid hysteria2 server address %q", addrStr)
		}
		return h, p, nil
	}
	trimmed := strings.TrimSuffix(strings.TrimPrefix(addrStr, "["), "]")
	if trimmed == "" {
		return "", "", fmt.Errorf("invalid hysteria2 server address %q", addrStr)
	}
	if strings.Contains(trimmed, ":") {
		if ip, ipErr := netip.ParseAddr(trimmed); ipErr != nil || !ip.Is6() {
			return "", "", fmt.Errorf("invalid hysteria2 server address %q", addrStr)
		}
	}
	return trimmed, "443", nil
}

// isPortHoppingPort returns whether the port string is a port hopping port.
// We consider a port string to be a port hopping port if it contains "-" or ",".
func isPortHoppingPort(port string) bool {
	return strings.Contains(port, "-") || strings.Contains(port, ",")
}
