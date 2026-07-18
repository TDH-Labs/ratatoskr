package yggadmin_test

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/tdhlabs/ratatoskr/internal/yggadmin"
)

// mockSocket starts a UNIX-socket listener that decodes one admin request per
// connection, hands it to handler, and writes handler's return value back as
// the reply envelope. The decoded request is also sent to reqCh so the test
// can assert on the wire framing. It returns the socket path.
//
// The socket lives under /tmp to stay well under the ~104-byte sun_path limit;
// macOS's default $TMPDIR is too long for AF_UNIX paths.
func mockSocket(t *testing.T, reqCh chan<- map[string]any, reply map[string]any) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ygg")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })

	sockPath := filepath.Join(dir, "y.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				var req map[string]any
				if err := json.NewDecoder(conn).Decode(&req); err != nil {
					return
				}
				if reqCh != nil {
					reqCh <- req
				}
				json.NewEncoder(conn).Encode(reply)
			}()
		}
	}()
	return sockPath
}

// TestSendNativeFraming asserts the client speaks Yggdrasil's native admin
// framing — {"keepalive":..,"request":..} — and NOT JSON-RPC, then unwraps the
// reply envelope's "response" field.
func TestSendNativeFraming(t *testing.T) {
	reqCh := make(chan map[string]any, 1)
	reply := map[string]any{
		"status": "success",
		"response": map[string]any{
			"address": "200:1234::1",
			"key":     "abc123",
		},
	}
	sock := mockSocket(t, reqCh, reply)

	c := &yggadmin.Client{SocketPath: sock}
	resp, err := c.Send("getSelf", nil)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	req := <-reqCh
	if req["request"] != "getSelf" {
		t.Errorf("request field = %v, want \"getSelf\"", req["request"])
	}
	if _, ok := req["keepalive"]; !ok {
		t.Error("native request is missing the keepalive field")
	}
	for _, k := range []string{"jsonrpc", "method", "id", "params"} {
		if _, ok := req[k]; ok {
			t.Errorf("request carries JSON-RPC key %q; expected native framing", k)
		}
	}

	if resp["address"] != "200:1234::1" {
		t.Errorf("response address = %v, want 200:1234::1", resp["address"])
	}
}

// TestSendArguments asserts arguments are passed through under the native
// "arguments" key.
func TestSendArguments(t *testing.T) {
	reqCh := make(chan map[string]any, 1)
	reply := map[string]any{"status": "success", "response": map[string]any{}}
	sock := mockSocket(t, reqCh, reply)

	c := &yggadmin.Client{SocketPath: sock}
	if _, err := c.Send("addPeer", map[string]any{"uri": "tcp://example.com:9001"}); err != nil {
		t.Fatalf("Send: %v", err)
	}

	req := <-reqCh
	args, ok := req["arguments"].(map[string]any)
	if !ok {
		t.Fatalf("arguments field missing or wrong type: %v", req["arguments"])
	}
	if args["uri"] != "tcp://example.com:9001" {
		t.Errorf("arguments.uri = %v", args["uri"])
	}
}

// TestSendErrorStatus: an error status from Yggdrasil is a protocol error, not
// a ConnError (so the HTTP layer returns 500, not 503).
func TestSendErrorStatus(t *testing.T) {
	reply := map[string]any{"status": "error", "error": "no such request"}
	sock := mockSocket(t, nil, reply)

	c := &yggadmin.Client{SocketPath: sock}
	_, err := c.Send("getSelf", nil)
	if err == nil {
		t.Fatal("want error for status!=success")
	}
	var ce *yggadmin.ConnError
	if errors.As(err, &ce) {
		t.Error("yggdrasil error status should not be a ConnError")
	}
}

// TestSendSocketMissing: a missing socket is a ConnError (maps to 503).
func TestSendSocketMissing(t *testing.T) {
	c := &yggadmin.Client{SocketPath: "/nonexistent/ratatoskr-test.sock"}
	_, err := c.Send("getSelf", nil)
	var ce *yggadmin.ConnError
	if !errors.As(err, &ce) {
		t.Errorf("missing socket should yield a ConnError, got %v", err)
	}
}
