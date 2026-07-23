package server

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tdhlabs/ratatoskr/internal/yggconf"
)

// preferredRegions are the low-latency regions bootstrap favours when picking
// public peers, matching the Python backend's list.
var preferredRegions = []string{
	"us", "united states", "canada", "europe", "germany",
	"france", "uk", "united kingdom", "netherlands",
}

// handleBootstrap mirrors the Python /api/bootstrap: fetch the public peer list,
// pick up to three (preferring low-latency regions), add them at runtime over
// the admin socket, and persist them. Returns the peers added and any failures.
func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	peerData, err := s.fetchPublicPeers()
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": fmt.Sprintf("Failed to fetch public peers: %v", err)})
		return
	}

	available := collectPeers(peerData, true)
	if len(available) == 0 {
		available = collectPeers(peerData, false)
	}
	if len(available) == 0 {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": "No public peers available"})
		return
	}

	selected := sample(available, 3)

	peersAdded := []string{}
	failures := []map[string]any{}
	for _, uri := range selected {
		if err := validatePeerURI(uri); err != nil {
			failures = append(failures, map[string]any{"uri": uri, "error": err.Error()})
			continue
		}
		if _, err := s.ygg.Send("addPeer", map[string]any{"uri": uri}); err != nil {
			failures = append(failures, map[string]any{"uri": uri, "error": err.Error()})
			continue
		}
		yggconf.PersistPeer(s.cfg.YggdrasilConfig, uri, true)
		peersAdded = append(peersAdded, uri)
	}

	if len(peersAdded) == 0 {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": "Failed to add any peers", "failures": failures})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "bootstrapped",
		"peers_added": peersAdded,
		"failures":    failures,
	})
}

func (s *Server) fetchPublicPeers() (map[string]any, error) {
	// The peers returned here are fed straight into the live crypto core via
	// addPeer and persisted, so this fetch is a trust boundary: whoever answers
	// it chooses who this node peers with. PUBLIC_PEERS_URL is operator-settable
	// and was not scheme-checked, so a plain http:// override (or an http
	// redirect) silently downgraded that boundary to anything on the path.
	// Require TLS; the response is still unsigned, which is a documented
	// residual — see the note in README/ARCHITECTURE.
	u, err := url.Parse(s.cfg.PublicPeersURL)
	if err != nil {
		return nil, fmt.Errorf("invalid public peers URL: %w", err)
	}
	// http is tolerated only for a loopback host (local mirror / test feed):
	// nothing leaves the machine, so there is no path to man-in-the-middle.
	if u.Scheme != "https" && !isLoopbackHost(u.Hostname()) {
		return nil, fmt.Errorf("public peers URL must use https (got %q)", u.Scheme)
	}
	client := &http.Client{
		Timeout: 10 * time.Second,
		// Don't let a redirect walk the fetch off TLS.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" && !isLoopbackHost(req.URL.Hostname()) {
				return fmt.Errorf("refusing redirect to non-https %q", req.URL.Scheme)
			}
			if len(via) >= 5 {
				return fmt.Errorf("too many redirects")
			}
			return nil
		},
	}
	resp, err := client.Get(s.cfg.PublicPeersURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	var data map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	return data, nil
}

// collectPeers flattens publicnodes.json (country -> {uri: meta} or [uri,...])
// into a list of peer URIs. With filterRegion set, only preferred-region
// countries are included. Iterating a JSON object yields its keys (the URIs),
// matching the Python `for uri in peers`.
func collectPeers(peerData map[string]any, filterRegion bool) []string {
	found := []string{}
	for country, peers := range peerData {
		if filterRegion && !regionPreferred(country) {
			continue
		}
		switch v := peers.(type) {
		case map[string]any:
			for uri := range v {
				if strings.Contains(uri, "://") {
					found = append(found, uri)
				}
			}
		case []any:
			for _, e := range v {
				if uri, ok := e.(string); ok && strings.Contains(uri, "://") {
					found = append(found, uri)
				}
			}
		}
	}
	return found
}

func regionPreferred(country string) bool {
	lc := strings.ToLower(country)
	for _, r := range preferredRegions {
		if strings.Contains(lc, r) {
			return true
		}
	}
	return false
}

// sample returns up to n random distinct elements of xs (Python random.sample).
//
// Uses crypto/rand rather than math/rand: this picks which public peers the
// node connects to, and a predictable choice is a (weak, but free to remove)
// lever for an adversary trying to get a node onto peers they control. A
// Fisher-Yates shuffle over a crypto/rand source is the same cost here.
func sample(xs []string, n int) []string {
	if n > len(xs) {
		n = len(xs)
	}
	perm := make([]int, len(xs))
	for i := range perm {
		perm[i] = i
	}
	for i := len(perm) - 1; i > 0; i-- {
		jBig, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			// crypto/rand failing is not survivable-but-ignorable here; fall
			// back to the unshuffled order rather than a predictable PRNG.
			break
		}
		j := int(jBig.Int64())
		perm[i], perm[j] = perm[j], perm[i]
	}
	out := make([]string, n)
	for i, j := range perm[:n] {
		out[i] = xs[j]
	}
	return out
}
