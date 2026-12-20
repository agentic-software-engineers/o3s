package capture

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"
)

// errNoDestination reports a datagram the kernel handed over without the destination it was headed for.
var errNoDestination = errors.New("the datagram came without its destination")

// transparent lets a socket take datagrams for addresses other than its own and send from them, as the kernel's
// transparent proxy asks, and sets what else the socket needs before it binds.
func transparent(more func(fd int) error) func(string, string, syscall.RawConn) error {
	return func(_, _ string, rc syscall.RawConn) error {
		var serr error
		err := rc.Control(func(fd uintptr) {
			serr = unix.SetsockoptInt(int(fd), unix.SOL_IP, unix.IP_TRANSPARENT, 1)
			// Set what else the socket needs once it is transparent
			if serr == nil {
				serr = more(int(fd))
			}
		})
		return errors.Join(err, serr)
	}
}

// flowListener is the transparent UDP listener the rules send every captured flow to, which learns each datagram's
// destination from the kernel.
type flowListener struct {
	*net.UDPConn
	oob []byte
}

// listenFlows opens the listener every captured UDP flow's first datagram reaches.
func listenFlows(ctx context.Context) (*flowListener, error) {
	lc := net.ListenConfig{Control: transparent(func(fd int) error {
		return unix.SetsockoptInt(fd, unix.SOL_IP, unix.IP_RECVORIGDSTADDR, 1)
	})}
	pc, err := lc.ListenPacket(ctx, "udp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(FlowPort)))
	// Hand back a listener that fails to open
	if err != nil {
		return nil, err
	}
	return &flowListener{UDPConn: pc.(*net.UDPConn), oob: make([]byte, unix.CmsgSpace(unix.SizeofSockaddrInet4))}, nil
}

// Next reads the next datagram with its source and the destination the kernel kept for it.
func (l *flowListener) Next(b []byte) (Datagram, error) {
	n, oobn, _, from, err := l.ReadMsgUDPAddrPort(b, l.oob)
	// Hand back a listener that fails to read
	if err != nil {
		return Datagram{}, err
	}
	to, err := origDst(l.oob[:oobn])
	// Hand back a datagram whose destination stays unknown
	if err != nil {
		return Datagram{}, err
	}
	return Datagram{From: netip.AddrPortFrom(from.Addr().Unmap(), from.Port()), To: to, Payload: b[:n]}, nil
}

// origDst reads the destination the kernel kept for a datagram from its control message, a sockaddr_in.
func origDst(oob []byte) (netip.AddrPort, error) {
	msgs, err := unix.ParseSocketControlMessage(oob)
	// Hand back control messages that fail to parse
	if err != nil {
		return netip.AddrPort{}, err
	}
	// Take the message that holds the destination
	for _, m := range msgs {
		// Take a message that holds an IPv4 destination
		if m.Header.Level == unix.SOL_IP && m.Header.Type == unix.IP_ORIGDSTADDR && len(m.Data) >= unix.SizeofSockaddrInet4 {
			return netip.AddrPortFrom(netip.AddrFrom4([4]byte(m.Data[4:8])), binary.BigEndian.Uint16(m.Data[2:4])), nil
		}
	}
	return netip.AddrPort{}, errNoDestination
}

// FlowSocket opens the socket of one UDP flow: bound to the flow's destination and connected to its source, so it
// answers from the destination and the kernel's transparent proxy steers the flow's later datagrams to it.
func FlowSocket(to, from netip.AddrPort) (net.Conn, error) {
	d := net.Dialer{
		LocalAddr: net.UDPAddrFromAddrPort(to),
		Control: transparent(func(fd int) error {
			return unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1)
		}),
	}
	return d.Dial("udp4", from.String())
}
