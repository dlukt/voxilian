package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestWorldEndpoint(t *testing.T) {
	for _, address := range []string{"ws://127.0.0.1:8080/ws", "wss://play.example.org/ws", "wss://play.example.org:443/ws"} {
		if !worldEndpoint(address) {
			t.Error("denied", address)
		}
	}
	for _, address := range []string{"", "http://127.0.0.1:8080/ws", "ws://localhost:8000/ws", "ws://127.0.0.1/ws", "ws://play.example.org:8080/ws", "wss://user@a/ws", "wss://a/ws?", "wss://a/ws#", "wss://a/ws/", "wss://a/%77s", "wss://a:0/ws", "wss://a:65536/ws", "wss://a:/ws", "wss://a../ws", "wss://a-/ws"} {
		if worldEndpoint(address) {
			t.Error("allowed", address)
		}
	}
}

func packet(data []byte) []byte {
	return append(binary.LittleEndian.AppendUint32(nil, uint32(len(data))), data...)
}

func TestWorldFraming(t *testing.T) {
	for _, n := range []int{12, 45, 65536} {
		input := bytes.Repeat([]byte{0xfc}, n)
		output, err := readWorldFrame(bytes.NewReader(packet(input)))
		if err != nil || !bytes.Equal(output, input) {
			t.Error("frame size", n)
		}
	}
	for _, p := range [][]byte{nil, {1, 2, 3}, packet(nil), packet(make([]byte, 11)), packet(make([]byte, 65537)), {255, 255, 255, 255}, {12, 0, 0, 0, 1}} {
		if _, err := readWorldFrame(bytes.NewReader(p)); err == nil {
			t.Error("accepted invalid size", len(p))
		}
	}
}

func TestWorldSocket(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	request := bytes.Repeat([]byte{0, 255, 15}, 24)
	response := bytes.Repeat([]byte{10, 0}, 32768)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer socket.CloseNow()
		typ, data, err := socket.Read(ctx)
		if err != nil || typ != websocket.MessageBinary || !bytes.Equal(data, request) {
			t.Error("client frame", err)
			return
		}
		for _, message := range [][]byte{response, request} {
			if err := socket.Write(ctx, websocket.MessageBinary, message); err != nil {
				t.Error(err)
				return
			}
		}
		_ = socket.Write(ctx, websocket.MessageText, []byte("do not relay text or close reasons"))
		_ = socket.Close(websocket.StatusNormalClosure, "test details")
	}))
	defer server.Close()
	in, send := io.Pipe()
	defer send.Close()
	go func() { _, _ = send.Write(packet(request)) }()
	var out bytes.Buffer
	streamWorld(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws", in, &out)
	if !bytes.Equal(out.Bytes(), append(packet(response), packet(request)...)) {
		t.Error("unexpected replies", out.Len())
	}
}

func TestWorldNoRedirect(t *testing.T) {
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	var out bytes.Buffer
	in, send := io.Pipe()
	defer send.Close()
	streamWorld(t.Context(), "ws"+strings.TrimPrefix(server.URL, "http")+"/ws", in, &out)
	if count.Load() != 1 || out.Len() != 0 {
		t.Error("redirect followed or leaked")
	}
}

func TestBrowserLauncherFailure(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux desktop integration")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "xdg-open"), []byte("#!/bin/sh\necho launcher-private >&2\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	b, err := newBroker("http://127.0.0.1:8180/realms/voxilian")
	if err != nil {
		t.Fatal(err)
	}
	in, cmd := io.Pipe()
	out, events := io.Pipe()
	done := make(chan struct{})
	go func() { defer close(done); defer events.Close(); serve(b, in, events, true) }()
	defer cmd.Close()
	defer out.Close()
	go func() { _, _ = io.WriteString(cmd, "login\nlogout\n") }()
	result := make(chan bool, 1)
	go func() {
		stream := json.NewDecoder(out)
		for _, kind := range []string{"browser", "unavailable", "signed_out"} {
			var got map[string]any
			if stream.Decode(&got) != nil || len(got) != 1 || got["kind"] != kind {
				result <- false
				return
			}
		}
		result <- true
	}()
	select {
	case ok := <-result:
		if !ok {
			t.Fatal("unexpected browser result or leaked URL")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("browser launcher failure left callback open")
	}
	<-done
}

func TestWorldInputEOF(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer socket.CloseNow()
		_, _, _ = socket.Read(r.Context())
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	var out bytes.Buffer
	streamWorld(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws", strings.NewReader(""), &out)
	if ctx.Err() != nil || out.Len() != 0 {
		t.Error("input EOF did not stop socket")
	}
}

func TestUnansweredWorldPing(t *testing.T) {
	// A broken route can leave both pipes open indefinitely. Accept the
	// connection and answer one ping, then silently drop the next pong.
	var pings atomic.Int32
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
			OnPingReceived: func(context.Context, []byte) bool {
				return pings.Add(1) == 1
			},
		})
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.CloseNow()
		_, _, _ = conn.Read(ctx)
	}))
	defer server.Close()
	in, send := io.Pipe()
	defer send.Close()
	var out bytes.Buffer
	relayWorld(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws", in, &out, 20*time.Millisecond, time.Second)
	if ctx.Err() != nil || pings.Load() != 2 || out.Len() != 0 {
		t.Errorf("idle connection did not retire after missing pong (%d pings)", pings.Load())
	}
}
