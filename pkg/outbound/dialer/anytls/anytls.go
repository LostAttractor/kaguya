package anytls

import (
	"cmp"
	"crypto/tls"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/LostAttractor/kaguya/pkg/outbound/common"
	"github.com/LostAttractor/kaguya/pkg/outbound/dialer"
	"github.com/LostAttractor/kaguya/pkg/outbound/netproxy"
	"github.com/LostAttractor/kaguya/pkg/outbound/protocol"
)

func init() {
	dialer.FromLinkRegister("anytls", NewAnytls)
}

type Anytls struct {
	link     string
	Auth     string
	Host     string
	Sni      string
	Insecure bool
}

func NewAnytls(link string) (dialer.Builder, *dialer.Property, error) {
	switch {
	case strings.HasPrefix(link, "anytls://"):
		s, name, err := parseAnytlsURL(link)
		if err != nil {
			return nil, nil, err
		}
		return s, &dialer.Property{
			Name:     name,
			Protocol: "anytls",
			Address:  s.Host,
			Link:     s.link,
		}, nil
	default:
		return nil, nil, dialer.InvalidParameterErr
	}
}

// parseAnytlsURL also returns the node name carried in the link's fragment.
func parseAnytlsURL(link string) (*Anytls, string, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, "", fmt.Errorf("parse AnyTLS proxy URL: %w", err.(*url.Error).Err)
	}
	host, portStr, err := net.SplitHostPort(u.Host)
	if err != nil || host == "" || portStr == "" {
		return nil, "", fmt.Errorf("parse AnyTLS proxy URL: missing host or port")
	}
	if port, err := strconv.ParseUint(portStr, 10, 16); err != nil || port == 0 {
		return nil, "", fmt.Errorf("parse AnyTLS proxy URL: invalid port %q", portStr)
	}
	auth := u.User.Username()
	if pass, ok := u.User.Password(); ok {
		auth += ":" + pass
	}
	q := u.Query()
	insecure, _ := strconv.ParseBool(q.Get("insecure"))
	antls := &Anytls{
		link:     link,
		Auth:     auth,
		Host:     u.Host,
		Sni:      cmp.Or(q.Get("sni"), host),
		Insecure: insecure,
	}
	return antls, u.Fragment, nil
}

func (s *Anytls) Build(option *dialer.ExtraOption, upstream dialer.Upstream) (netproxy.Layer, error) {
	tlsConfig := &tls.Config{
		ServerName:         s.Sni,
		InsecureSkipVerify: s.Insecure || option.AllowInsecure,
		KeyLogWriter:       common.KeyLogWriterForHost(option.KeyLogWriter, s.Sni),
	}
	return protocol.Build("anytls", upstream, protocol.Header{
		ProxyAddress: s.Host,
		Password:     s.Auth,
		TlsConfig:    tlsConfig,
	})
}
