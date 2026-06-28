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
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

const dialTimeout = 3 * time.Second

// ConnError indicates a failure to reach or talk to the Yggdrasil admin socket
// — the socket is missing, the dial is refused, an I/O timeout occurs, or the
// reply is empty. The HTTP layer maps these to 503 Service Unavailable,
// mirroring the Python backend's ConnectionError handling. Protocol-level
// failures (an unparseable reply, or an error status from Yggdrasil) are
// returned as plain errors and map to 502 (Python's ValueError) instead.
type ConnError struct{ Err error }

func (e *ConnError) Error() string { return e.Err.Error() }
func (e *ConnError) Unwrap() error { return e.Err }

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
		return nil, &ConnError{fmt.Errorf("dial %s: %w", c.SocketPath, err)}
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(dialTimeout))

	req := adminRequest{Keepalive: false, Request: request, Arguments: arguments}
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return nil, &ConnError{fmt.Errorf("write request: %w", err)}
	}

	var resp adminResponse
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		// A timeout, broken connection, or empty reply is a connectivity
		// failure (503, Python's ConnectionError); a non-empty but unparseable
		// reply is a protocol error (502, Python's ValueError).
		var netErr net.Error
		if errors.As(err, &netErr) || errors.Is(err, io.EOF) {
			return nil, &ConnError{fmt.Errorf("read response: %w", err)}
		}
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if resp.Status != "success" {
		return nil, fmt.Errorf("yggdrasil error: %s", resp.Error)
	}
	return resp.Response, nil
}
