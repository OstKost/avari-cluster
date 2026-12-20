#!/bin/bash
# Executed by NoCloud, only in a dedicated guest.
set -euo pipefail
[[ $(cat /var/lib/cloud/data/instance-id) =~ ^avari-build-[a-f0-9]{32}$ && $(uname -m) == aarch64 && -c /dev/ttyAMA0 ]] || exit 1
exec >/dev/ttyAMA0 2>&1
trap 'printf "\nAVARI_BUILD FAILED %d\n" "$LINENO"; systemctl --no-block poweroff' ERR
mkdir /run/lab-repo /run/lab-seed
mount -t iso9660 -o ro,nosuid,nodev,noexec /dev/disk/by-label/cidata /run/lab-seed
tar --no-same-owner -xf /run/lab-seed/repo.tar -C /run/lab-repo
chmod -R a+rX /run/lab-repo
test -r /usr/share/keyrings/debian-archive-keyring.gpg
echo 'deb [signed-by=/usr/share/keyrings/debian-archive-keyring.gpg by-hash=no] file:/run/lab-repo trixie main' >/run/lab.list
mkdir /run/lab-lists
opts=(-o Dir::Etc::sourcelist=/run/lab.list -o Dir::Etc::sourceparts=- -o Dir::State::lists=/run/lab-lists -o Acquire::Languages=none -o Acquire::AllowInsecureRepositories=false -o APT::Get::AllowUnauthenticated=false)
apt-get "${opts[@]}" --error-on=any update
DEBIAN_FRONTEND=noninteractive apt-get "${opts[@]}" --no-install-recommends -y install nftables wireguard-tools
dpkg-query -W nftables wireguard-tools
umount /run/lab-seed
apt-get clean
rm -f /etc/ssh/ssh_host_* /var/lib/systemd/random-seed
cloud-init clean --logs --machine-id --seed
sync
printf '\nAVARI_BUILD READY\n'
systemctl --no-block poweroff
