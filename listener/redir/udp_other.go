//go:build !freebsd

package redir

import (
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/listener/tproxy"
)

type UDPListener = tproxy.UDPListener

func NewUDP(addr string, tunnel C.Tunnel) (*UDPListener, error) {
	return tproxy.NewUDP(addr, tunnel)
}
