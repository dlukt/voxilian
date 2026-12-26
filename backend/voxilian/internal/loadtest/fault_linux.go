//go:build linux

package loadtest

import (
	"context"
	"errors"
	"net"
	"syscall"
)

// ConnectFault always uses the same loopback-only transport and
// credential checks as Connect. Close releases a parked reader even
// when it cannot observe that the server has already closed its end.
func ConnectFault(ctx context.Context, address string, p Profile, token string, fault Fault) (*Client, error) {
	switch fault {
	case WithholdACK:
		return connect(ctx, address, p, token, nil, fault)
	case StallReader:
		// On Linux the normal loopback socket can buffer many times the
		// entire application ACK window. Negotiate small segments and a
		// narrow receive window before the handshake so a non-reading
		// viewer actually blocks its writer. All server limits stay intact.
		d := &net.Dialer{Control: func(_, _ string, raw syscall.RawConn) error {
			var option error
			err := raw.Control(func(fd uintptr) {
				option = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF, 1024)
				if option == nil {
					option = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_TCP, syscall.TCP_MAXSEG, 256)
				}
			})
			return errors.Join(err, option)
		}}
		return connect(ctx, address, p, token, d, fault)
	default:
		return nil, errors.New("unknown client fault")
	}
}
