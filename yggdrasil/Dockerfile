# Yggdrasil node image with a Commander-aware entrypoint.
#
# The stock image generates a config but does not point the admin socket at a
# shared path. We wrap it so the socket, interface name and inbound listener are
# deterministic and visible to the Commander backend.
FROM yggdrasilnetwork/yggdrasil:latest

COPY entrypoint.sh /commander-entrypoint.sh
RUN chmod +x /commander-entrypoint.sh

ENTRYPOINT ["/commander-entrypoint.sh"]
