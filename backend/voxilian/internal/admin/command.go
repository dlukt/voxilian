package admin

import (
	"errors"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dlukt/voxilian/internal/proto"
)

type Action string

const (
	CreateAccount   Action = "create-account"
	CreateCharacter Action = "create-character"
	Grant           Action = "grant"
	Revoke          Action = "revoke"
	Kick            Action = "kick"
	SaveNow         Action = "save-now"
	Spawn           Action = "spawn"
	Teleport        Action = "teleport"
	Give            Action = "give"
)

type Scope string

const (
	Access Scope = "access"
	Chat   Scope = "chat"
)

// Command is a normalized, validated argument vector. Subject, Name and
// Reason are private inputs. Never log the entire struct.
type Command struct {
	Action                Action
	Scope                 Scope
	Subject, Name, Reason string
	Seconds               uint32
	X, Z                  int32
	Proto, Quantity       uint16
	Slot                  uint8
}

var ErrArguments = errors.New("invalid operator arguments")

func validSubject(s string) bool {
	if len(s) == 0 || len(s) > 255 {
		return false
	}
	for i := range len(s) {
		if s[i] < 33 || s[i] > 126 {
			return false
		}
	}
	return true
}

func number(s string) uint16 {
	v, err := strconv.ParseUint(s, 10, 16)
	if err != nil {
		return 0
	}
	return uint16(v)
}

func (c *Command) point(x, z string) bool {
	a, e := strconv.ParseInt(x, 10, 32)
	b, f := strconv.ParseInt(z, 10, 32)
	if e != nil || f != nil {
		return false
	}
	c.X, c.Z = int32(a), int32(b)
	return true
}

// Parse accepts only the positional grammar in §11.3. Never include a
// rejected argument in errors. Callers on both sides use the same parser.
func Parse(args []string) (Command, error) {
	if len(args) == 0 || len(args) > proto.MaxAdminArgs {
		return Command{}, ErrArguments
	}
	for _, a := range args {
		if len(a) > proto.MaxAdminArgBytes || !utf8.ValidString(a) || strings.TrimSpace(a) == "" || strings.IndexFunc(a, unicode.IsControl) >= 0 {
			return Command{}, ErrArguments
		}
	}
	verb, a := Action(args[0]), args[1:]
	if verb == "ban" {
		verb = Revoke
		a = append([]string{string(Access)}, a...)
	}
	c := Command{Action: verb}
	switch verb {
	case SaveNow:
		if len(a) != 0 {
			return Command{}, ErrArguments
		}
		return c, nil
	case Kick, CreateAccount:
		if len(a) != 1 {
			return Command{}, ErrArguments
		}
		c.Subject = a[0]
	case Grant, Revoke:
		if (verb == Grant && len(a) != 2) || (verb == Revoke && len(a) != 4) {
			return Command{}, ErrArguments
		}
		c.Scope, c.Subject = Scope(a[0]), a[1]
		if c.Scope != Access && c.Scope != Chat {
			return Command{}, ErrArguments
		}
		if verb == Revoke {
			sec, err := strconv.ParseUint(a[2], 10, 32)
			if err != nil || sec > 31536000 {
				return Command{}, ErrArguments
			}
			c.Seconds, c.Reason = uint32(sec), a[3]
		}
	case Spawn:
		if len(a) != 3 || !c.point(a[1], a[2]) {
			return Command{}, ErrArguments
		}
		c.Proto = number(a[0])
		if c.Proto == 0 {
			return Command{}, ErrArguments
		}
		return c, nil
	case CreateCharacter, Give, Teleport:
		if (verb == CreateCharacter && len(a) != 3) || (verb != CreateCharacter && len(a) != 4) || (a[1] != "0" && a[1] != "1") {
			return Command{}, ErrArguments
		}
		c.Subject, c.Slot = a[0], a[1][0]-'0'
		switch verb {
		case CreateCharacter:
			c.Name = a[2]
		case Give:
			c.Proto, c.Quantity = number(a[2]), number(a[3])
			if c.Proto == 0 || c.Quantity == 0 {
				return Command{}, ErrArguments
			}
		case Teleport:
			if !c.point(a[2], a[3]) {
				return Command{}, ErrArguments
			}
		}
	default:
		return Command{}, ErrArguments
	}
	if !validSubject(c.Subject) {
		return Command{}, ErrArguments
	}
	return c, nil
}
