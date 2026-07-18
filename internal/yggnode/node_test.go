package yggnode

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/tdhlabs/ratatoskr/internal/yggadmin"
)

// mockSocket starts a UNIX-socket listener answering admin requests from table
// (request name -> response payload), recording the last request seen. It
// returns the socket path and a pointer to the recorded request map.
func mockSocket(t *testing.T, table map[string]map[string]any) (string, *map[string]any) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "yggnode")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })

	sock := filepath.Join(dir, "y.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })

	last := &map[string]any{}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			func() {
				defer conn.Close()
				var req map[string]any
				if json.NewDecoder(conn).Decode(&req) != nil {
					return
				}
				*last = req
				name, _ := req["request"].(string)
				payload, ok := table[name]
				if !ok {
					json.NewEncoder(conn).Encode(map[string]any{"status": "error", "error": "unknown"})
					return
				}
				json.NewEncoder(conn).Encode(map[string]any{"status": "success", "response": payload})
			}()
		}
	}()
	return sock, last
}

func TestSocketNodeSelfAndPeers(t *testing.T) {
	sock, _ := mockSocket(t, map[string]map[string]any{
		"getSelf":  {"address": "200:1234::1", "key": "k"},
		"getPeers": {"peers": []any{map[string]any{"key": "p1"}}},
	})
	n := NewSocketNode(sock)

	self, err := n.Self()
	if err != nil {
		t.Fatalf("Self: %v", err)
	}
	if self["address"] != "200:1234::1" {
		t.Errorf("Self address = %v", self["address"])
	}

	peers, err := n.Peers()
	if err != nil {
		t.Fatalf("Peers: %v", err)
	}
	if list, _ := peers["peers"].([]any); len(list) != 1 {
		t.Errorf("Peers = %v", peers["peers"])
	}
}

func TestSocketNodeAddRemovePeerSendsURI(t *testing.T) {
	sock, last := mockSocket(t, map[string]map[string]any{"addPeer": {}, "removePeer": {}})
	n := NewSocketNode(sock)

	if err := n.AddPeer("tls://x:9001"); err != nil {
		t.Fatalf("AddPeer: %v", err)
	}
	if (*last)["request"] != "addPeer" {
		t.Errorf("request = %v, want addPeer", (*last)["request"])
	}
	if args, _ := (*last)["arguments"].(map[string]any); args["uri"] != "tls://x:9001" {
		t.Errorf("addPeer uri = %v", args["uri"])
	}

	if err := n.RemovePeer("tls://x:9001"); err != nil {
		t.Fatalf("RemovePeer: %v", err)
	}
	if (*last)["request"] != "removePeer" {
		t.Errorf("request = %v, want removePeer", (*last)["request"])
	}
}

// A missing socket must surface as a yggadmin.ConnError so the HTTP layer maps
// it to 503 (not 502). This pins the error-propagation contract of the seam.
func TestSocketNodeConnErrorPropagates(t *testing.T) {
	n := NewSocketNode("/nonexistent/yggdrasil.sock")
	_, err := n.Self()
	var ce *yggadmin.ConnError
	if !errors.As(err, &ce) {
		t.Fatalf("want *yggadmin.ConnError, got %T (%v)", err, err)
	}
}
