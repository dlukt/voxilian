package proto

// Operator command and private reply (§6.3). The command is an argument
// vector. Authorization and semantic validation happen at the server.
const (
	MaxAdminArgs     = 5
	MaxAdminArgBytes = 256
)

type AdminCommand struct{ Args []string }

func (m AdminCommand) Encode(e *Encoder) {
	e.Count(len(m.Args), MaxAdminArgs)
	if e.Err() != nil {
		return
	}
	for _, arg := range m.Args {
		e.Entry(func(child *Encoder) error {
			child.String(arg, MaxAdminArgBytes)
			return child.Err()
		})
	}
}

func DecodeAdminCommand(d *Decoder) (AdminCommand, error) {
	n, err := d.Count(MaxAdminArgs)
	if err != nil {
		return AdminCommand{}, err
	}
	args := make([]string, n)
	for i := range args {
		entry, err := d.Entry()
		if err != nil {
			return AdminCommand{}, err
		}
		args[i], err = entry.String(MaxAdminArgBytes)
		if err != nil {
			return AdminCommand{}, err
		}
	}
	d.SkipRemaining()
	return AdminCommand{Args: args}, nil
}

type AdminResult struct {
	RequestSeq uint32
	Status     uint8
}

func (m AdminResult) Encode(e *Encoder) {
	e.U32(m.RequestSeq)
	e.U8(m.Status)
}

func DecodeAdminResult(d *Decoder) (AdminResult, error) {
	seq, err := d.U32()
	if err != nil {
		return AdminResult{}, err
	}
	status, err := d.U8()
	if err != nil {
		return AdminResult{}, err
	}
	d.SkipRemaining()
	return AdminResult{RequestSeq: seq, Status: status}, nil
}
