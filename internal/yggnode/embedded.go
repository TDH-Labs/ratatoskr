package yggnode

import (
	"errors"
	"io"

	"github.com/yggdrasil-network/yggdrasil-go/src/config"
	"github.com/yggdrasil-network/yggdrasil-go/src/core"
)

// This file pins the upstream Yggdrasil dependency and compile-verifies the
// src/core + src/config API surface Ratatoskr will embed. It is a skeleton: the
// methods are not yet wired (they return errEmbeddedNotWired) — Phase 2 in
// EMBED_PROGRESS.md fills in identity/peer mapping from *core.Core, and Phase 3
// adds the in-process kernel TUN. Keeping this seam present from Phase 1 means
// the dependency, its transitive tree, and its cross-compilation are gated now,
// before any behavior depends on them.

var errEmbeddedNotWired = errors.New(
	"yggnode: embedded core not yet wired (see EMBED_PROGRESS.md Phases 2-3)")

// EmbeddedNode backs Node with an in-process *core.Core instead of the admin
// socket. Not yet functional; see the file comment.
type EmbeddedNode struct {
	core *core.Core
}

// NewEmbeddedNode wraps an already-constructed *core.Core. Construction of the
// Core from an on-disk config (preserving PrivateKey) lands in Phase 2.
func NewEmbeddedNode(c *core.Core) *EmbeddedNode {
	return &EmbeddedNode{core: c}
}

func (n *EmbeddedNode) Self() (map[string]any, error) {
	if n.core == nil {
		return nil, errEmbeddedNotWired
	}
	return nil, errEmbeddedNotWired // Phase 2: map GetSelf/Address/Subnet/PublicKey
}

func (n *EmbeddedNode) Peers() (map[string]any, error) {
	if n.core == nil {
		return nil, errEmbeddedNotWired
	}
	return nil, errEmbeddedNotWired // Phase 2: map GetPeers
}

func (n *EmbeddedNode) AddPeer(uri string) error {
	return errEmbeddedNotWired // Phase 2: core.AddPeer(url, sintf)
}

func (n *EmbeddedNode) RemovePeer(uri string) error {
	return errEmbeddedNotWired // Phase 2: core.RemovePeer(url, sintf)
}

// LoadNodeConfig parses a Yggdrasil JSON/HJSON config (as written on disk by the
// existing entrypoint) into a *config.NodeConfig, preserving PrivateKey. It
// compile-verifies the config-loading surface Phase 2 relies on; not yet called
// from a live path.
func LoadNodeConfig(r io.Reader) (*config.NodeConfig, error) {
	cfg := config.GenerateConfig()
	if _, err := cfg.ReadFrom(r); err != nil {
		return nil, err
	}
	return cfg, nil
}

// compile-time assertion that EmbeddedNode satisfies Node.
var _ Node = (*EmbeddedNode)(nil)
