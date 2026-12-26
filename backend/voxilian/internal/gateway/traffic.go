package gateway

import "github.com/dlukt/voxilian/internal/proto"

// TrafficObserver receives only machine-readable wire metadata. Calls
// can be concurrent and must not wait on I/O. There is one notification
// per successful physical frame, including direct terminal writes.
type TrafficObserver interface {
	Socket(open bool)
	Frame(out bool, opcode uint16, size int, code uint16)
}

func (w *wsConnection) observeWrite(frame []byte) {
	h, p, err := proto.DecodeFrame(frame)
	var code uint16
	if err == nil && h.Opcode == proto.OpcodeError {
		code, _ = p.U16()
	}
	w.traffic.Frame(true, h.Opcode, len(frame), code)
}
