// Package yggadmin implements the Yggdrasil admin socket protocol.
// Yggdrasil does NOT speak JSON-RPC. A request is a single JSON object:
//
//	{"keepalive": false, "request": "getSelf", "arguments": {...}}
//
// and the reply is:
//
//	{"request": {...}, "response": {...}, "status": "success"}
//
// or, on failure:
//
//	{"request": {...}, "status": "error", "error": "..."}
package yggadmin

import (
	"encoding/json"
	"fmt"
	"net"
	"time"
)

const dialTimeout = 3 * time.Second

type Client struct {
	SocketPath string
}

type adminRequest struct {
	Keepalive bool           `json:"keepalive"`
	Request   string         `json:"request"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

type adminResponse struct {
	Status   string         `json:"status"`
	Response map[string]any `json:"response"`
	Error    string         `json:"error"`
}

// Send sends a single admin request and returns the response payload.
func (c *Client) Send(request string, arguments map[string]any) (map[string]any, error) {
	conn, err := net.DialTimeout("unix", c.SocketPath, dialTimeout)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", c.SocketPath, err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(dialTimeout))

	req := adminRequest{Keepalive: false, Request: request, Arguments: arguments}
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return nil, fmt.Errorf("write request: %w", err)
	}

	var resp adminResponse
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.Status != "success" {
		return nil, fmt.Errorf("yggdrasil error: %s", resp.Error)
	}
	return resp.Response, nil
}
