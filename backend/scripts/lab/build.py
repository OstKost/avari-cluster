"""Prepare and probe a private copy of a Debian ARM64 lab image."""
import argparse
import hashlib
import os
from pathlib import Path
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import tarfile

import run

MIRROR = "https://deb.debian.org/debian/"
RELEASE = "dists/trixie/InRelease"
RELEASE_SHA256 = "bfacad4ca61899ce20d4a0d439f29339f66541561b67506364efb88e27dee870"
INDEX = "dists/trixie/main/binary-arm64/Packages.xz"
INDEX_SHA256 = "5b9a010e6730e4019e90fcb81c92ad59f061955890d691b7d111637d3f8d3dab"
# Only public Debian archives. APT verifies signed metadata and package digests
# inside the guest, independently of host-side transport.
PACKAGES = (
    "i/iptables/libxtables12_1.8.11-2",
    "j/jansson/libjansson4_2.14-2+b3",
    "libb/libbsd/libbsd0_0.12.2-2",
    "libe/libedit/libedit2_3.1-20250104-1",
    "libm/libmd/libmd0_1.1.0-2+b1",
    "libm/libmnl/libmnl0_1.0.5-3",
    "libn/libnftnl/libnftnl11_1.2.9-1",
    "n/nftables/libnftables1_1.1.3-1",
    "n/nftables/nftables_1.1.3-1",
    "w/wireguard/wireguard-tools_1.0.20210914-3",
)


def download(seed, name, pin=None, *, source=None):
    target = seed / name
    target.parent.mkdir(parents=True, exist_ok=True)
    subprocess.run(["/usr/bin/curl", "-q", "--fail", "--silent", "--show-error",
                    "--max-time", "90", "--max-filesize", "24000000",
                    "-o", target, source or MIRROR + name], check=True)
    if pin and hashlib.sha256(target.read_bytes()).hexdigest() != pin:
        raise ValueError(f"{name}: metadata or artifact digest changed, review pins")


def prepare(work, image, expected):
    run.copy_image(image, work / "disk.qcow2", expected)
    seed = work / "seed"
    seed.mkdir()
    repo = work / "repo"
    download(repo, RELEASE, RELEASE_SHA256)
    download(repo, INDEX, INDEX_SHA256)
    for package in PACKAGES:
        download(repo, f"pool/main/{package}_arm64.deb")
    boot(work, repo, seed, "build.sh")


def boot(work, repo, seed, script):
    # Keep case and long filenames even with ISO9660-only guest mounts.
    with tarfile.open(seed / "repo.tar", "w") as archive:
        for directory in sorted(p.name for p in repo.iterdir()):
            archive.add(repo / directory, arcname=directory)
    (seed / "meta-data").write_text("instance-id: avari-build-" + os.urandom(16).hex() +
                                    "\nlocal-hostname: avari-build\n")
    shutil.copyfile(Path(__file__).with_name(script), seed / "user-data")
    firmware = Path("/opt/homebrew/share/qemu")
    shutil.copyfile(firmware / "edk2-aarch64-vars.fd", work / "vars.fd")
    subprocess.run(["hdiutil", "makehybrid", "-quiet", "-iso", "-joliet",
                    "-default-volume-name", "cidata", "-o", "seed.iso", "seed"],
                   cwd=work, check=True, timeout=30)
    subprocess.run([
        "/opt/homebrew/bin/qemu-system-aarch64", "-machine", "virt", "-accel", "hvf",
        "-cpu", "host", "-smp", "2", "-m", "2048", "-display", "none",
        "-monitor", "none", "-nic", "none", "-serial", "file:serial.log", "-no-reboot",
        "-drive", f"if=pflash,format=raw,readonly=on,file={firmware}/edk2-aarch64-code.fd",
        "-drive", "if=pflash,format=raw,file=vars.fd",
        "-drive", "if=virtio,format=qcow2,file=disk.qcow2",
        "-drive", "if=virtio,format=raw,readonly=on,file=seed.iso",
    ], cwd=work, check=True, timeout=300)
    serial = (work / "serial.log").read_bytes()
    markers = [line for line in serial.splitlines() if line.startswith(b"AVARI_BUILD ")]
    if markers != [b"AVARI_BUILD READY"]:
        for line in serial.splitlines():
            if line.startswith((b"E:", b"W:", b"AVARI_BUILD ", b"mount:", b"/run/lab-repo", b"Err:", b"Ign:", b"  File", b"make", b"modprobe:", b"tar:")):
                print(ascii(line[:240]), file=sys.stderr)
        raise ValueError("offline install failed")


def main(builder=None, *, require_awg=False):
    builder = builder or prepare
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("image", type=Path)
    parser.add_argument("--sha512", required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    if not re.fullmatch("[a-fA-F0-9]{128}", args.sha512):
        parser.error("require 128 hex digits for SHA-512")
    if os.path.lexists(args.output):
        parser.error("output already exists")
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(143))
    try:
        with tempfile.TemporaryDirectory(prefix="avari-build-", dir=args.output.parent) as tmp:
            work = Path(tmp).resolve()
            builder(work, args.image, args.sha512)
            disk = work / "disk.qcow2"
            digest = hashlib.sha512()
            with disk.open("rb") as src:
                while chunk := src.read(1024 * 1024):
                    digest.update(chunk)
            sha = digest.hexdigest()
            probe = subprocess.run([sys.executable, "-B", run.__file__, disk, "--sha512", sha],
                                   capture_output=True, text=True)
            print(probe.stdout, end="")
            if probe.returncode not in ((0,) if require_awg else (0, 2)) or not all(
                    k + " OK" in probe.stdout.splitlines() for k in run.CHECKS
                    if require_awg or k not in ("amneziawg", "awg_tools")):
                raise ValueError("isolated probe failed: " + probe.stderr)
            disk.chmod(0o600)
            os.link(disk, args.output)
            print(sha, args.output)
            return 0
    except (OSError, ValueError, subprocess.SubprocessError) as err:
        print(f"build: {err}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
