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
    # The config holds the node's PrivateKey — scope umask 077 to just this
    # subshell so $CONF (and the transient $CONF.raw) land 0600 instead of
    # the ambient default (typically 0644, world-readable), without changing
    # the umask the yggdrasil daemon itself runs under below (which governs
    # the admin socket file it creates — the backend container in the other
    # service needs to open that, so it must keep its normal permissions).
    (
        umask 077
        # Modern `yggdrasil -genconf` omits AdminListen (it defaults internally to
        # /var/run/yggdrasil.sock), so a sed-replace would silently no-op and the
        # socket would land outside the shared volume. Strip any AdminListen line and
        # inject ours as the first key so it always points at the shared path.
        yggdrasil -genconf -json | grep -v '"AdminListen"' > "$CONF.raw"
        {
            echo '{'
            echo '  "AdminListen": "unix://'"$SOCK"'",'
            sed '1d' "$CONF.raw"
        } > "$CONF"
        rm -f "$CONF.raw"
    )
    sed -i \
        -e 's#"IfName": *"[^"]*"#"IfName": "'"$IFNAME"'"#' \
        -e 's#"Listen": *\[ *\]#"Listen": ["tls://[::]:'"$PORT"'"]#' \
        "$CONF"
    # Re-assert 0600 after sed -i. The umask 077 above only governs files
    # created inside that subshell; `sed -i` rewrites $CONF afterwards and
    # whether it preserves the original mode is implementation-dependent
    # (GNU/BSD/busybox differ). This file holds the node's PrivateKey and lives
    # on a volume shared with the other container, so the mode is not something
    # to leave to sed.
    chmod 600 "$CONF"
fi

echo "[commander] Starting Yggdrasil (admin socket: $SOCK)"
exec yggdrasil -useconffile "$CONF"
