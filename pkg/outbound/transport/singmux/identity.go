package singmux

import "github.com/LostAttractor/kaguya/pkg/outbound/dialer"

func (s *Config) ConnectionIdentity() string {
	return dialer.ConfigIdentity("singmux", s)
}
