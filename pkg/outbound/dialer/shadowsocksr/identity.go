package shadowsocksr

import "github.com/LostAttractor/kaguya/pkg/outbound/dialer"

func (s *ShadowsocksR) ConnectionIdentity() string {
	config := *s
	config.Name = ""
	return dialer.ConfigIdentity("shadowsocksr", config)
}
