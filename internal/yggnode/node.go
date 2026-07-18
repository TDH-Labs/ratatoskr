// Package yggnode is the seam between Ratatoskr's HTTP server and the Yggdrasil
// data plane. The server depends only on the Node interface, so the underlying
// mesh node can be either the out-of-process daemon (reached over its admin
// socket, SocketNode) or — in a later phase — an embedded core.Core running in
// this same process. Both back the identical HTTP API.
//
// The four methods mirror exactly the four admin-socket calls the server has
// ever used (getSelf, getPeers, addPeer, removePeer). Self and Peers return the
// raw admin-response maps so the existing field-normalization in the HTTP layer
// (pick / normalizePeer) is untouched; an implementation must reproduce those
// shapes. Errors are returned unwrapped so the HTTP layer's status mapping
// (yggadmin.ConnError -> 503, other -> 502) keeps working.
package yggnode

import "github.com/tdhlabs/ratatoskr/internal/yggadmin"

// Node is the mesh data plane as the HTTP server sees it.
type Node interface {
	// Self returns this node's identity/build info (the getSelf response map:
	// address, key, subnet, routing_entries, build_name, build_version).
	Self() (map[string]any, error)
	// Peers returns the getPeers response map ({"peers": [...]}), each peer a
	// raw map to be normalized by the caller.
	Peers() (map[string]any, error)
	// AddPeer adds a peer by URI, effective immediately.
	AddPeer(uri string) error
	// RemovePeer removes a peer by URI.
	RemovePeer(uri string) error
}

// SocketNode backs Node with the out-of-process Yggdrasil daemon over its admin
// socket. It is a thin, behavior-preserving wrapper around yggadmin.Client: the
// requests, response maps, and error values are exactly what the server used
// before this seam existed.
type SocketNode struct {
	client *yggadmin.Client
}

// NewSocketNode returns a Node backed by the admin socket at socketPath.
func NewSocketNode(socketPath string) *SocketNode {
	return &SocketNode{client: &yggadmin.Client{SocketPath: socketPath}}
}

func (n *SocketNode) Self() (map[string]any, error) {
	return n.client.Send("getSelf", nil)
}

func (n *SocketNode) Peers() (map[string]any, error) {
	return n.client.Send("getPeers", nil)
}

func (n *SocketNode) AddPeer(uri string) error {
	_, err := n.client.Send("addPeer", map[string]any{"uri": uri})
	return err
}

func (n *SocketNode) RemovePeer(uri string) error {
	_, err := n.client.Send("removePeer", map[string]any{"uri": uri})
	return err
}

// compile-time assertion that SocketNode satisfies Node.
var _ Node = (*SocketNode)(nil)
