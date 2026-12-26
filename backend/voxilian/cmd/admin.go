package cmd

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/dlukt/voxilian/internal/admin"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/spf13/cobra"
)

func newAdminCmd() *cobra.Command {
	var endpoint string
	c := &cobra.Command{
		Use:   "admin --url URL VERB [ARG...]",
		Short: "Run one authenticated operator command (read access token from stdin)",
		Long: `Read one access token from standard input. Put --url before the verb.
Use a trusted WSS endpoint, or literal loopback WS for development.
Use the exact issuer subject for SUB. SLOT is 0 or 1. Quote multiword
names and reasons as a single argument. Zero seconds means permanent.

  create-account SUB
  create-character SUB SLOT NAME
  grant access|chat SUB
  revoke access|chat SUB SECONDS REASON
  kick SUB
  ban SUB SECONDS REASON
  save-now
  spawn PROTO X Z
  teleport SUB SLOT X Z
  give SUB SLOT PROTO QTY       (development server only)`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := admin.Parse(args); err != nil {
				return err
			}
			if !validAdminURL(endpoint) {
				return errors.New("admin requires --url with WSS or literal loopback WS and no credentials, query or fragment")
			}
			token, err := readAdminToken(cmd.InOrStdin())
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
			defer cancel()
			if err := submitAdmin(ctx, endpoint, token, args); err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), admin.Success)
			return err
		},
	}
	c.Flags().StringVar(&endpoint, "url", "", "Game WebSocket URL (required)")
	// Signed coordinates and reasons beginning with a dash are positional.
	c.Flags().SetInterspersed(false)
	return c
}

func validAdminURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#") {
		return false
	}
	if u.Scheme == "wss" {
		return true
	}
	ip, err := netip.ParseAddr(u.Hostname())
	return u.Scheme == "ws" && err == nil && ip.Zone() == "" && ip.IsLoopback()
}

func readAdminToken(r io.Reader) (string, error) {
	invalid := errors.New("expected a single access token on standard input")
	line, err := bufio.NewReaderSize(r, proto.MaxAccessTokenBytes+3).ReadSlice('\n')
	if err != nil && err != io.EOF {
		return "", invalid
	}
	line = bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))
	if len(line) == 0 || len(line) > proto.MaxAccessTokenBytes {
		return "", invalid
	}
	for _, b := range line {
		if b <= 32 || b > 126 {
			return "", invalid
		}
	}
	return string(line), nil
}

func submitAdmin(ctx context.Context, endpoint, token string, args []string) error {
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	c, _, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{HTTPClient: client})
	if err != nil {
		return errors.New("operator connection failed")
	}
	defer c.CloseNow()
	c.SetReadLimit(proto.MaxFrameSize)
	hello := proto.Hello{ProtoVersion: 1, ClientVersion: 1, AccessToken: token}
	welcome, err := adminExchange(ctx, c, 1, proto.OpcodeHello, hello.Encode, proto.OpcodeWelcome)
	if err != nil {
		return fmt.Errorf("operator login: %w", err)
	}
	if _, err = proto.DecodeWelcome(welcome); err != nil {
		return errors.New("invalid operator welcome")
	}
	const seq = 2
	d, err := adminExchange(ctx, c, seq, proto.OpcodeAdminCommand, proto.AdminCommand{Args: args}.Encode, proto.OpcodeAdminResult)
	if err != nil {
		return fmt.Errorf("check outcome before retrying: %w", err)
	}
	result, err := proto.DecodeAdminResult(d)
	if err != nil || result.RequestSeq != seq || result.Status > uint8(admin.Unavailable) {
		return errors.New("invalid operator response, check outcome before retrying")
	}
	if status := admin.Status(result.Status); status != admin.Success {
		if status == admin.Unavailable {
			return errors.New("unavailable, check outcome before retrying")
		}
		return fmt.Errorf("operator request: %s", status)
	}
	return nil
}

// Network and peer-provided text are untrusted. Report only fixed local
// messages and the machine-readable error code.
func adminExchange(ctx context.Context, c *websocket.Conn, seq uint32, op uint16, encode func(*proto.Encoder), want uint16) (*proto.Decoder, error) {
	frame, err := proto.EncodeFrame(proto.Header{Opcode: op, MsgVersion: proto.MessageVersion1, Seq: seq}, func(e *proto.Encoder) error { encode(e); return e.Err() })
	if err != nil || c.Write(ctx, websocket.MessageBinary, frame) != nil {
		return nil, errors.New("send failed")
	}
	typ, b, err := c.Read(ctx)
	if err != nil || typ != websocket.MessageBinary {
		return nil, errors.New("no binary response")
	}
	h, d, err := proto.DecodeFrame(b)
	if err != nil {
		return nil, errors.New("malformed response")
	}
	if h.Opcode == proto.OpcodeError {
		if msg, err := proto.DecodeErrorMessage(d); err == nil {
			return nil, fmt.Errorf("server error code %d", msg.Code)
		}
	}
	if h.Opcode != want {
		return nil, errors.New("unexpected response")
	}
	return d, nil
}

func init() { rootCmd.AddCommand(newAdminCmd()) }
