# Yggdrasil node image with a Commander-aware entrypoint.
#
# The stock image generates a config but does not point the admin socket at a
# shared path. We wrap it so the socket, interface name and inbound listener are
# deterministic and visible to the Commander backend.
#
# Upstream's official image is published to GHCR; the old Docker Hub reference
# (yggdrasilnetwork/yggdrasil) no longer resolves.
#
# Pinned by digest (not :latest) — this image is the actual VPN crypto core
# and holds every node's PrivateKey once running, so an unreviewed upstream
# change (or a compromised/mutated tag) must not adopt silently on rebuild.
# Digest resolved from :latest on 2026-07-22; bump deliberately after checking
# the Yggdrasil release notes, then re-pin.
FROM ghcr.io/yggdrasil-network/yggdrasil-go@sha256:4336038d411245817006f5d1007f6d806f21144c5249592ecc208d89bd1e13c7

COPY entrypoint.sh /commander-entrypoint.sh
RUN chmod +x /commander-entrypoint.sh

# semgrep's missing-user-entrypoint fires here too, and the answer is the same
# as in the root Dockerfile (see the long note there for the measurements).
# This container has an even shorter path to "must be root": it creates the
# ygg0 TUN device and generates /etc/yggdrasil/yggdrasil.conf containing the
# node PrivateKey at 0600. Dropping to a non-root UID loses the capabilities
# Docker granted (measured: CapEff 0 at UID 65532) and would require the key
# file to be group-readable by the other container's user.
# nosemgrep: dockerfile.security.missing-user-entrypoint.missing-user-entrypoint
ENTRYPOINT ["/commander-entrypoint.sh"]
