#!/bin/bash
# NoCloud user-data. Run only inside the disposable ARM guest.
set -u
[[ $(cat /var/lib/cloud/data/instance-id 2>/dev/null) =~ ^avari-[a-f0-9]{32}$ ]] || exit 1
[[ $(id -u) == 0 && $(uname -m) == aarch64 && -c /dev/ttyAMA0 ]] || exit 1
exec >/dev/ttyAMA0 2>&1
probe() {
    local state=OK
    "$@" >/dev/null 2>&1 || state=UNAVAILABLE
    printf '\nAVARI_LAB %s %s\n' "$1" "$state"
}
linux() { [[ $(uname -s) == Linux ]]; }
debian13() { (source /etc/os-release && [[ $ID == debian && $VERSION_ID == 13 ]]); }
systemd() { [[ $(cat /proc/1/comm) == systemd ]] && systemctl show -p Version; }
capabilities() {
    local mask
    mask=$(awk '/^CapEff:/ {print $2}' /proc/self/status)
    # CAP_NET_ADMIN, CAP_NET_RAW and CAP_SYS_ADMIN in the probe process
    (( (16#$mask & 0x203000) == 0x203000 ))
}
netns() { ip netns add avari-probe && ip -n avari-probe link set lo up; }
tun() { ip netns exec avari-probe ip tuntap add dev tunlab mode tun; }
nftables() { ip netns exec avari-probe nft add table inet lab; }
wireguard() { ip -n avari-probe link add wglab type wireguard; }
amneziawg() { ip -n avari-probe link add awglab type amneziawg; }
wg_tools() { wg --version && command -v wg-quick; }
awg_tools() { awg --version && command -v awg-quick; }
for name in linux debian13 systemd capabilities netns tun nftables wireguard amneziawg wg_tools awg_tools; do
    probe "$name"
done
ip netns del avari-probe 2>/dev/null || true
printf '\nAVARI_LAB END\n'
systemctl --no-block poweroff
