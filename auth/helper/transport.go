package main

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
)

var worldAddress = regexp.MustCompile(`^wss?://[a-zA-Z0-9.-]+(:[0-9]{1,5})?/ws$`)
var hostLabel = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

func worldEndpoint(address string) bool {
	if !worldAddress.MatchString(address) {
		return false
	}
	u, err := url.Parse(address)
	if err != nil || len(u.Hostname()) > 253 {
		return false
	}
	for _, part := range strings.Split(u.Hostname(), ".") {
		if !hostLabel.MatchString(part) {
			return false
		}
	}
	if p := u.Port(); p != "" {
		port, err := strconv.ParseUint(p, 10, 16)
		if err != nil || port == 0 {
			return false
		}
	}
	return u.Scheme == "wss" || (u.Hostname() == "127.0.0.1" && u.Port() != "")
}

const maxWorldFrame = 64 << 10

func readWorldFrame(in io.Reader) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(in, header[:]); err != nil {
		return nil, err
	}
	n := binary.LittleEndian.Uint32(header[:])
	if n < 12 || n > maxWorldFrame {
		return nil, errors.New("invalid frame size")
	}
	data := make([]byte, n)
	_, err := io.ReadFull(in, data)
	return data, err
}

// One process per connection. Only length-prefixed binary messages cross
// the private pipe. The game owns sequences, acknowledgements and retries.
// Never follow a redirect with the waiting Hello or relay close reasons.
func streamWorld(parent context.Context, address string, in io.Reader, out io.Writer) {
	relayWorld(parent, address, in, out, 15*time.Second, 10*time.Second)
}

func relayWorld(parent context.Context, address string, in io.Reader, out io.Writer, interval, timeout time.Duration) {
	if !worldEndpoint(address) {
		return
	}
	ctx, stop := context.WithCancel(parent)
	defer stop()
	dial, cancel := context.WithTimeout(ctx, 10*time.Second)
	socket, _, err := websocket.Dial(dial, address, &websocket.DialOptions{
		HTTPClient: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	})
	cancel()
	if err != nil {
		return
	}
	defer socket.CloseNow()
	socket.SetReadLimit(maxWorldFrame)
	// A silent network loss may never deliver the gateway's own ping or
	// close frame. Probe transport connectivity even on an idle character.
	// The read loop processes pongs without consuming a game sequence.
	go func() {
		defer stop()
		pulse := time.NewTicker(interval)
		defer pulse.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-pulse.C:
				check, finish := context.WithTimeout(ctx, timeout)
				err := socket.Ping(check)
				finish()
				if err != nil {
					return
				}
			}
		}
	}()
	// An input EOF also interrupts a blocked network read. On remote
	// disconnect main exits even if stdin is still waiting for a command.
	go func() {
		defer stop()
		for {
			data, err := readWorldFrame(in)
			if err != nil || ctx.Err() != nil {
				return
			}
			send, finish := context.WithTimeout(ctx, 10*time.Second)
			err = socket.Write(send, websocket.MessageBinary, data)
			finish()
			if err != nil {
				return
			}
		}
	}()
	for {
		typ, data, err := socket.Read(ctx)
		if err != nil || typ != websocket.MessageBinary || len(data) < 12 || len(data) > maxWorldFrame {
			return
		}
		var header [4]byte
		binary.LittleEndian.PutUint32(header[:], uint32(len(data)))
		if n, err := out.Write(header[:]); err != nil || n != len(header) {
			return
		}
		if n, err := out.Write(data); err != nil || n != len(data) {
			return
		}
	}
}
