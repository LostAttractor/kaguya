package http

import "github.com/LostAttractor/kaguya/pkg/outbound/dialer"

func (s *HTTP) ConnectionIdentity() string {
	config := *s
	config.Name = ""
	return dialer.ConfigIdentity("http", config)
}
