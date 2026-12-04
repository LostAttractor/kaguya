package hysteria2

import "github.com/LostAttractor/kaguya/pkg/outbound/dialer"

func (s *Hysteria2) ConnectionIdentity() string {
	config := *s
	config.Name = ""
	return dialer.ConfigIdentity("hysteria2", config)
}
