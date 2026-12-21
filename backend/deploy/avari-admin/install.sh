#!/bin/sh
set -eu

if [ "$(id -u)" -ne 0 ]; then
    echo "install.sh must run as root" >&2
    exit 1
fi

BIN="${1:?usage: install.sh /path/to/avari-admin}"
CONFIG="${2:-/etc/avari-admin/config.json}"
UNIT_DIR="${UNIT_DIR:-/etc/systemd/system}"
SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"

if [ ! -x "$BIN" ]; then
    echo "binary is not executable: $BIN" >&2
    exit 1
fi
if [ ! -f "$CONFIG" ]; then
    echo "install config in /etc/avari-admin first: $CONFIG" >&2
    exit 1
fi
if ! id avari-admin >/dev/null 2>&1; then
    useradd --system --home-dir /var/lib/avari-admin --shell /usr/sbin/nologin avari-admin
fi
install -d -o avari-admin -g avari-admin -m 0700 /etc/avari-admin /var/lib/avari-admin
install -m 0755 "$BIN" /usr/local/bin/avari-admin
install -m 0644 "$SCRIPT_DIR/avari-admin.service" "$UNIT_DIR/avari-admin.service"
chown root:avari-admin "$CONFIG"
chmod 0640 "$CONFIG"
systemctl daemon-reload
systemctl enable --now avari-admin
sleep 1
systemctl --no-pager --full status avari-admin | sed -n '1,12p'
