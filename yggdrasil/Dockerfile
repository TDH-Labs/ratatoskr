# Yggdrasil node image with a Commander-aware entrypoint.
#
# The stock image generates a config but does not point the admin socket at a
# shared path. We wrap it so the socket, interface name and inbound listener are
# deterministic and visible to the Commander backend.
#
# Upstream's official image is published to GHCR; the old Docker Hub reference
# (yggdrasilnetwork/yggdrasil) no longer resolves.
FROM ghcr.io/yggdrasil-network/yggdrasil-go:latest

COPY entrypoint.sh /commander-entrypoint.sh
RUN chmod +x /commander-entrypoint.sh

ENTRYPOINT ["/commander-entrypoint.sh"]
