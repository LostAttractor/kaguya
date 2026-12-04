package shadowsocks

import "github.com/LostAttractor/kaguya/pkg/outbound/netproxy"

func (c *TCPConn) DependencyLease() *netproxy.Lease { return netproxy.DependencyOf(c.Conn) }
func (c *UdpConn) DependencyLease() *netproxy.Lease { return netproxy.DependencyOf(c.Conn) }
