#!/bin/sh
#
# Generate a Yggdrasil config on first boot and start the node.
#
# We generate JSON (so the Commander backend can read/write it safely without
# losing the PrivateKey) and then pin three settings:
#   * AdminListen -> the socket path shared with the backend container
#   * IfName      -> a deterministic interface name for exit-node NAT rules
#   * Listen      -> an inbound listener so peers can connect (invites work)
#
# An existing config is never modified, so node identity and user edits persist.
set -e

CONF="${YGGDRASIL_CONFIG:-/etc/yggdrasil/yggdrasil.conf}"
SOCK="${YGGDRASIL_SOCKET:-/var/run/yggdrasil/yggdrasil.sock}"
PORT="${PEER_LISTEN_PORT:-9001}"
IFNAME="${YGGDRASIL_IFNAME:-ygg0}"

mkdir -p "$(dirname "$CONF")" "$(dirname "$SOCK")"

if [ ! -f "$CONF" ]; then
    echo "[commander] Generating Yggdrasil config at $CONF"
    yggdrasil -genconf -json > "$CONF"
    sed -i \
        -e 's#"AdminListen": *"[^"]*"#"AdminListen": "unix://'"$SOCK"'"#' \
        -e 's#"IfName": *"[^"]*"#"IfName": "'"$IFNAME"'"#' \
        -e 's#"Listen": *\[ *\]#"Listen": ["tls://[::]:'"$PORT"'"]#' \
        "$CONF"
fi

echo "[commander] Starting Yggdrasil (admin socket: $SOCK)"
exec yggdrasil -useconffile "$CONF"
