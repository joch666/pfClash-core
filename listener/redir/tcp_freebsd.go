// Trial for FreeBSD 14.4/amd64 with IPv4 PF rdr on the loopback address.
// The launcher passes an O_RDONLY /dev/pf descriptor at fd 3. It must
// restrict this descriptor to DIOCNATLOOK before exec in production.
package redir

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"sync"
	"unsafe"

	"github.com/metacubex/mihomo/adapter/inbound"
	"github.com/metacubex/mihomo/common/pool"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/transport/socks5"
	"golang.org/x/sys/unix"
)

// sys/net/pfvar.h, struct pfioc_natlook. Ports are in network order.
type natLook struct {
	Addr                          [4][16]byte
	Port                          [4][2]byte
	Family, Proto, Direction, Pad uint8
}

const (
	natLookup = uintptr(0xc0004417 | unsafe.Sizeof(natLook{})<<16)
	pfOut     = 2
	pfFD      = 3
)

var (
	pfOnce sync.Once
	pfErr  error
)

func query(q *natLook) error {
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, pfFD, natLookup, uintptr(unsafe.Pointer(q)))
	if errno != 0 {
		return errno
	}
	return nil
}

func checkPF() error {
	pfOnce.Do(func() {
		if os.Getenv("PFCLASH_PF_FD") != "3" {
			pfErr = errors.New("expected PFCLASH_PF_FD=3")
			return
		}
		flags, err := unix.FcntlInt(pfFD, unix.F_GETFL, 0)
		if err != nil || flags&unix.O_ACCMODE != unix.O_RDONLY {
			pfErr = errors.New("expected a read-only PF descriptor")
			return
		}
		unix.CloseOnExec(pfFD)
		// Defense in depth, even in the isolated test guest.
		request := natLookup
		_, _, errno := unix.Syscall(unix.SYS_CAP_IOCTLS_LIMIT, pfFD, uintptr(unsafe.Pointer(&request)), 1)
		if errno != 0 {
			pfErr = fmt.Errorf("cap_ioctls_limit: %w", errno)
			return
		}
		if err := query(&natLook{}); err != unix.EINVAL {
			pfErr = fmt.Errorf("unexpected PF probe result: %v", err)
		}
	})
	return pfErr
}

func original(peer, local netip.AddrPort, proto uint8) (netip.AddrPort, error) {
	var zero netip.AddrPort
	src, dst := peer.Addr().Unmap(), local.Addr().Unmap()
	if !src.Is4() || !dst.Is4() || !dst.IsLoopback() || src.IsLoopback() || src.IsUnspecified() || peer.Port() == 0 || local.Port() == 0 {
		return zero, errors.New("not an IPv4 loopback redirect")
	}
	if err := checkPF(); err != nil {
		return zero, err
	}
	q := natLook{Family: unix.AF_INET, Proto: proto, Direction: pfOut}
	copy(q.Addr[0][:4], src.AsSlice())
	copy(q.Addr[1][:4], dst.AsSlice())
	binary.BigEndian.PutUint16(q.Port[0][:], peer.Port())
	binary.BigEndian.PutUint16(q.Port[1][:], local.Port())
	if err := query(&q); err != nil {
		return zero, err
	}
	ip := netip.AddrFrom4([4]byte(q.Addr[3][:4]))
	port := binary.BigEndian.Uint16(q.Port[3][:])
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || port == 0 {
		return zero, errors.New("invalid PF destination")
	}
	return netip.AddrPortFrom(ip, port), nil
}

func parserPacket(conn net.Conn) (socks5.Addr, error) {
	peer, ok := conn.RemoteAddr().(*net.TCPAddr)
	if !ok {
		return nil, errors.New("expected TCP peer")
	}
	local, ok := conn.LocalAddr().(*net.TCPAddr)
	if !ok {
		return nil, errors.New("expected TCP listener")
	}
	target, err := original(peer.AddrPort(), local.AddrPort(), unix.IPPROTO_TCP)
	if err != nil {
		return nil, err
	}
	return socks5.AddrFromStdAddrPort(target), nil
}

type UDPListener struct {
	c    *net.UDPConn
	addr string
}

func (l *UDPListener) Close() error       { return l.c.Close() }
func (l *UDPListener) RawAddress() string { return l.addr }
func (l *UDPListener) Address() string    { return l.c.LocalAddr().String() }

type pfPacket struct {
	c    *net.UDPConn
	peer netip.AddrPort
	buf  []byte
}

func (p *pfPacket) LocalAddr() net.Addr { return net.UDPAddrFromAddrPort(p.peer) }
func (p *pfPacket) InAddr() net.Addr    { return p.c.LocalAddr() }
func (p *pfPacket) Data() []byte        { return p.buf }
func (p *pfPacket) Drop()               { _ = pool.Put(p.buf); p.buf = nil }

// PF reverses the redirect on replies from the very same UDP socket.
func (p *pfPacket) WriteBack(data []byte, _ net.Addr) (int, error) {
	return p.c.WriteToUDPAddrPort(data, p.peer)
}

func NewUDP(addr string, tunnel C.Tunnel) (*UDPListener, error) {
	local, err := netip.ParseAddrPort(addr)
	if err != nil || !local.Addr().Is4() || !local.Addr().IsLoopback() || local.Port() == 0 {
		return nil, errors.New("only a fixed IPv4 loopback redir-port is supported")
	}
	if err := checkPF(); err != nil {
		return nil, err
	}
	c, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(local))
	if err != nil {
		return nil, err
	}
	tag := inbound.WithInName("DEFAULT-REDIR")
	go func() {
		for {
			b := pool.Get(65536)
			n, peer, err := c.ReadFromUDPAddrPort(b)
			if err != nil {
				_ = pool.Put(b)
				if errors.Is(err, net.ErrClosed) {
					return
				}
				continue
			}
			target, err := original(peer, local, unix.IPPROTO_UDP)
			if err != nil {
				_ = pool.Put(b)
				continue
			}
			p := &pfPacket{c: c, peer: peer, buf: b[:n]}
			tunnel.HandleUDPPacket(inbound.NewPacket(socks5.AddrFromStdAddrPort(target), p, C.REDIR, tag))
		}
	}()
	return &UDPListener{c: c, addr: addr}, nil
}
