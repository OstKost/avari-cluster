#!/bin/bash
# Executed by NoCloud, only in a dedicated guest.
set -euo pipefail
[[ $(cat /var/lib/cloud/data/instance-id) =~ ^avari-build-[a-f0-9]{32}$ && $(uname -m) == aarch64 && -c /dev/ttyAMA0 ]] || exit 1
# Keep serial-getty from resetting the console while the build is running.
systemctl mask --runtime --now serial-getty@ttyAMA0.service
exec >/run/avari-build.log 2>&1
trap 'tail -25 /run/avari-build.log >/dev/ttyAMA0; printf "\nAVARI_BUILD FAILED %d\n" "$LINENO" >/dev/ttyAMA0; systemctl --no-block poweroff' ERR
mkdir /run/lab-repo /run/lab-seed
mount -t iso9660 -o ro,nosuid,nodev,noexec /dev/disk/by-label/cidata /run/lab-seed
tar --no-same-owner -xf /run/lab-seed/repo.tar -C /run/lab-repo
chmod -R a+rX /run/lab-repo
test -r /usr/share/keyrings/debian-archive-keyring.gpg
echo 'deb [signed-by=/usr/share/keyrings/debian-archive-keyring.gpg by-hash=no] file:/run/lab-repo trixie main' >/run/lab.list
test "$(uname -r)" = "6.12.122+deb13-arm64"
echo 'deb [signed-by=/usr/share/keyrings/debian-archive-keyring.gpg by-hash=no] file:/run/lab-repo trixie-security main' >>/run/lab.list
mkdir /run/lab-lists
opts=(-o Dir::Etc::sourcelist=/run/lab.list -o Dir::Etc::sourceparts=- -o Dir::State::lists=/run/lab-lists -o Acquire::Languages=none -o Acquire::AllowInsecureRepositories=false -o APT::Get::AllowUnauthenticated=false)
apt-get "${opts[@]}" --error-on=any update
DEBIAN_FRONTEND=noninteractive apt-get "${opts[@]}" --no-install-recommends -y install \
    linux-headers-6.12.122+deb13-arm64=6.12.122-1 gcc make pkg-config libc6-dev libelf-dev libmnl-dev libcap-dev
work=$(mktemp -d /var/tmp/avari-awg.XXXXXXXX)
for part in module tools; do
    mkdir "$work/$part"
    tar --no-same-owner --strip-components=1 -xzf "/run/lab-repo/$part.tar.gz" -C "$work/$part"
done
make -j2 -C "$work/module/src" module
make -C "$work/module/src" module-install
modprobe amneziawg
make -j2 -C "$work/tools/src"
make -C "$work/tools/src" WITH_WGQUICK=yes WITH_SYSTEMDUNITS=no install
awg --version
command -v awg-quick
rm -rf -- "$work"
umount /run/lab-seed
apt-get clean
rm -f /etc/ssh/ssh_host_* /var/lib/systemd/random-seed
cloud-init clean --logs --machine-id --seed
sync
printf '\nAVARI_BUILD READY\n' >/dev/ttyAMA0
systemctl --no-block poweroff
