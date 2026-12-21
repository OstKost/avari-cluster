"""E01-S04-T04.a — disposable Debian 13 ARM64 capability probe on macOS."""
import argparse
import hashlib
import os
from pathlib import Path
import platform
import re
import shutil
import signal
import subprocess
import sys
import tempfile

CHECKS = ("linux debian13 systemd capabilities netns tun nftables wireguard "
          "amneziawg wg_tools awg_tools").split()


def copy_image(image, destination, expected):
    if not image.is_file():
        raise ValueError("expected a local regular qcow2 file")
    digest = hashlib.sha512()
    with image.open("rb") as src, destination.open("xb") as dst:
        while chunk := src.read(1024 * 1024):
            digest.update(chunk)
            dst.write(chunk)
    if digest.hexdigest() != expected.lower():
        raise ValueError("SHA-512 mismatch")
    with destination.open("rb") as disk:
        header = disk.read(104)
    version = int.from_bytes(header[4:8], "big")
    if len(header) < 104 or header[:4] != b"QFI\xfb" or version not in (2, 3):
        raise ValueError("expected qcow2 v2 or v3")
    if any(header[8:20]) or (version == 3 and header[79] & 4):
        raise ValueError("backing files and external data files are forbidden")


def report(serial):
    records = [line for line in serial.splitlines() if line.startswith(b"AVARI_LAB ")]
    if not records or records[-1] != b"AVARI_LAB END":
        raise ValueError("missing final serial marker")
    rows = []
    for line in records[:-1]:
        match = re.fullmatch(rb"AVARI_LAB (\w+) (OK|UNAVAILABLE)", line)
        if not match:
            raise ValueError("unexpected serial record")
        rows.append(tuple(value.decode() for value in match.groups()))
    if [key for key, _ in rows] != CHECKS:
        raise ValueError("incomplete or unexpected serial probe output")
    for key, value in rows:
        print(key, value)
    return 0 if all(value == "OK" for _, value in rows) else 2


def run(args, work):
    copy_image(args.image, work / "disk.qcow2", args.sha512)
    if platform.system() != "Darwin" or platform.machine() != "arm64":
        raise ValueError("requires Apple Silicon macOS with HVF")
    qemu = Path("/opt/homebrew/bin/qemu-system-aarch64")
    firmware = Path("/opt/homebrew/share/qemu")
    shutil.copyfile(firmware / "edk2-aarch64-vars.fd", work / "vars.fd")
    seed = work / "seed"
    seed.mkdir()
    (seed / "meta-data").write_text("instance-id: avari-" + os.urandom(16).hex() +
                                    "\nlocal-hostname: avari-probe\n")
    script = "probe.sh"
    if args.runtime:
        script = "direct.sh"
        shutil.copyfile(args.runtime, seed / "runtime")
    if args.vless_cluster:
        shutil.copyfile(args.vless_cluster, seed / "vless-client")
    if args.mieru_cluster:
        (seed / "mieru-cluster").touch()
    if args.combined:
        (seed / "combined").touch()
    if args.hy2_test or args.mieru_test:
        script = "adapter.sh"
        shutil.copyfile(args.hy2_test or args.mieru_test, seed / "adapter-test")
        if args.mieru_test:
            (seed / "mieru").touch()
    if args.xray_test:
        script = "xray.sh"
        shutil.copyfile(args.xray_test, seed / "xray-test")
        shutil.copyfile(args.xray, seed / "xray")
    if args.cluster:
        for name in ("avari-node", "avari-membership", "replay"):
            shutil.copyfile(args.cluster / name, seed / name)
    if args.previous_bundle:
        script = "upgrade.sh"
        shutil.copytree(args.previous_bundle, seed / "bundle-old")
        shutil.copytree(args.release_bundle, seed / "bundle-new")
        shutil.copytree(Path(__file__).resolve().parents[1] / "release", seed / "scripts/release")
        shutil.copytree(Path(__file__).resolve().parents[2] / "packaging/systemd", seed / "packaging/systemd")
        (seed / "packaging/release").mkdir(parents=True)
        shutil.copyfile(Path(__file__).resolve().parents[2] / "packaging/release/compat.json", seed / "packaging/release/compat.json")
    elif args.release_bundle:
        script = "release.sh"
        shutil.copytree(args.release_bundle, seed / "bundle")
        shutil.copytree(Path(__file__).resolve().parents[1] / "release", seed / "scripts/release")
        shutil.copytree(Path(__file__).resolve().parents[2] / "packaging/systemd", seed / "packaging/systemd")
        (seed / "packaging/release").mkdir(parents=True)
        shutil.copyfile(Path(__file__).resolve().parents[2] / "packaging/release/compat.json", seed / "packaging/release/compat.json")
    if args.cascade:
        script = "cascade.sh"
        shutil.copyfile(args.runtime, seed / "runtime")
    if args.cascade_proto:
        script = "cascade_proto.sh"
        shutil.copyfile(args.runtime, seed / "runtime")
        shutil.copyfile(args.cascade_probe, seed / "cascade-probe")
        (seed / "proto").write_text(args.cascade_proto + "\n")
    if args.reboot:
        (seed / "reboot").touch()
        for name in ("avari-node", "avari-membership", "avari-backup", "replay"):
            shutil.copyfile(args.service_bin / name, seed / ("service-" + name))
        units = Path(__file__).resolve().parents[2] / "packaging/systemd"
        shutil.copyfile(units / "avari-runtime.service", seed / "runtime.service")
        shutil.copyfile(units / "avari-node.service", seed / "node.service")
        shutil.copyfile(units / "maintenance", seed / "maintenance")
        shutil.copyfile(units / "check-legacy", seed / "check-legacy")
        shutil.copyfile(Path(__file__).with_name("service.sh"), seed / "service.sh")
    shutil.copyfile(Path(__file__).with_name(script), seed / "user-data")
    subprocess.run(["hdiutil", "makehybrid", "-quiet", "-iso", "-joliet",
                    "-default-volume-name", "cidata", "-o", "seed.iso", "seed"],
                   cwd=work, check=True, timeout=30)
    command = [
        qemu, "-machine", "virt", "-accel", "hvf", "-cpu", "host", "-smp", "2",
        "-m", "2048", "-display", "none", "-monitor", "none", "-nic", "none",
        "-serial", "file:serial.log", "-no-reboot",
        "-drive", f"if=pflash,format=raw,readonly=on,file={firmware}/edk2-aarch64-code.fd",
        "-drive", "if=pflash,format=raw,file=vars.fd",
        "-drive", "if=virtio,format=qcow2,file=disk.qcow2",
        "-drive", "if=virtio,format=raw,readonly=on,file=seed.iso",
    ]
    subprocess.run(command, cwd=work, check=True, timeout=args.timeout)
    serial = (work / "serial.log").read_bytes()
    if args.reboot:
        direct_report(serial, "SAVED")
        (work / "serial.log").rename(work / "first.log")
        subprocess.run(command, cwd=work, check=True, timeout=args.timeout)
        return direct_report((work / "serial.log").read_bytes(), "RESTORED")
    if args.xray_test:
        return direct_report(serial, "VLESS" if args.runtime else "XRAY")
    if args.vless_cluster:
        return direct_report(serial, "VLESS_CLUSTER")
    if args.mieru_cluster:
        return direct_report(serial, "MIERU_CLUSTER")
    if args.combined:
        return direct_report(serial, "COMBINED")
    if args.previous_bundle:
        return direct_report(serial, "UPGRADE")
    if args.release_bundle:
        return direct_report(serial, "RELEASE")
    if args.cascade_proto:
        return direct_report(serial, "CASCADE_HY2" if args.cascade_proto == "hy2" else "CASCADE_MIERU")
    if args.cascade:
        return direct_report(serial, "CASCADE")
    if args.mieru_test:
        return direct_report(serial, "MIERU")
    if args.hy2_test:
        return direct_report(serial, "HY2")
    if args.runtime:
        return direct_report(serial, "CLUSTER" if args.cluster else "OK")
    return report(serial)


def direct_report(serial, expected="OK"):
    rows = [line for line in serial.splitlines() if line.startswith(b"AVARI_DIRECT ")]
    if rows != [b"AVARI_DIRECT " + expected.encode()]:
        if expected in ("XRAY","VLESS"):
            for line in serial.splitlines():
                if re.fullmatch(rb"(core_test|xray_test|port_test)\.go:[0-9]+|--- FAIL: Test(Xray(Direct|Sessions)|VLESSPort)|panic: runtime error", line):
                    print(line.decode())
        for line in rows:
            if re.fullmatch(rb"AVARI_DIRECT FAILED [0-9]+", line):
                print(line.decode())
        raise ValueError("Direct scenario incomplete")
    print({"VLESS_CLUSTER": "VLESS cluster OK", "VLESS": "VLESS RuntimePort OK", "XRAY": "Xray Direct OK", "HY2": "Hy2 Direct OK", "MIERU": "Mieru Direct OK", "RELEASE": "Release deploy OK", "CASCADE": "AWG Cascade VM OK", "CASCADE_HY2": "Hy2 Cascade VM OK", "CASCADE_MIERU": "Mieru Cascade VM OK", "UPGRADE": "Release upgrade/rollback VM OK"}.get(expected, f"AWG Direct {expected}"), flush=True)
    return 0


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("image", type=Path)
    parser.add_argument("--sha512", required=True)
    parser.add_argument("--xray-test", type=Path, help="Linux arm64 VLESS Direct test binary")
    parser.add_argument("--xray", type=Path, help="Linux arm64 Xray binary")
    parser.add_argument("--runtime", type=Path, help="test Linux arm64 runtime on disposable AWG guest")
    parser.add_argument("--timeout", type=int, default=240)
    parser.add_argument("--service-bin", type=Path, help="directory with Linux arm64 Node, membership CLI, backup and replay test for --reboot")
    parser.add_argument("--reboot", action="store_true", help="cold boot the same disposable disk after revocation")
    parser.add_argument("--cluster", type=Path, help="directory with Linux arm64 Node, membership CLI and replay test")
    parser.add_argument("--hy2-test", type=Path, help="Linux arm64 Hy2 lifecycle test binary")
    parser.add_argument("--combined", action="store_true", help="use Hy2 through Node alongside active AWG")
    parser.add_argument("--mieru-test", type=Path, help="Linux arm64 Mieru lifecycle test binary")
    parser.add_argument("--mieru-cluster", action="store_true", help="use Mieru through Node alongside active AWG")
    parser.add_argument("--vless-cluster", type=Path, help="Linux arm64 Xray client for distributed VLESS with AWG")
    parser.add_argument("--release-bundle", type=Path, help="Linux arm64 release bundle directory with SHA256SUMS for E08-S01 deploy/smoke/diagnose")
    parser.add_argument("--previous-bundle", type=Path, help="previous release bundle for E08-S04 upgrade/rollback VM scenario (with --release-bundle)")
    parser.add_argument("--cascade", action="store_true", help="run real Entry+2 Exit AWG cascade POC scenario")
    parser.add_argument("--cascade-proto", choices=["hy2", "mieru"], help="run real Entry+2 Exit Hy2/Mieru cascade POC scenario")
    parser.add_argument("--cascade-probe", type=Path, help="Linux arm64 cascade client probe test binary")
    args = parser.parse_args()
    if args.vless_cluster and (not args.cluster or args.combined or args.mieru_cluster):
        parser.error("--vless-cluster requires --cluster without another protocol scenario")
    if (args.xray or args.xray_test) and (not args.xray or not args.xray_test or
            args.cluster or args.reboot or args.hy2_test or args.mieru_test or args.combined or args.mieru_cluster):
        parser.error("--xray and --xray-test require each other and a dedicated scenario")
    if args.mieru_cluster and (not args.cluster or args.combined):
        parser.error("--mieru-cluster requires --cluster without --combined")
    if args.combined and not args.cluster:
        parser.error("--combined requires --cluster")
    if args.mieru_test and (not args.runtime or args.reboot or args.cluster or args.hy2_test):
        parser.error("--mieru-test requires --runtime and no other scenario")
    if args.hy2_test and (not args.runtime or args.reboot or args.cluster):
        parser.error("--hy2-test requires --runtime without --cluster or --reboot")
    if args.cluster and (not args.runtime or args.reboot):
        parser.error("--cluster requires --runtime and a single boot")
    if args.reboot != bool(args.service_bin):
        parser.error("--service-bin and --reboot must be used together")
    if args.reboot and not args.runtime:
        parser.error("--reboot requires --runtime")
    if args.cascade and (not args.runtime or any([args.xray, args.xray_test, args.cluster, args.reboot, args.hy2_test, args.mieru_test, args.combined, args.mieru_cluster, args.vless_cluster, args.release_bundle, args.cascade_proto])):
        parser.error("--cascade requires --runtime and a dedicated scenario")
    if args.cascade_proto and (not args.runtime or not args.cascade_probe or any([args.xray, args.xray_test, args.cluster, args.reboot, args.hy2_test, args.mieru_test, args.combined, args.mieru_cluster, args.vless_cluster, args.release_bundle, args.cascade])):
        parser.error("--cascade-proto requires --runtime, --cascade-probe and a dedicated scenario")
    if args.cascade_probe and not args.cascade_proto:
        parser.error("--cascade-probe requires --cascade-proto")
    if args.previous_bundle and not args.release_bundle:
        parser.error("--previous-bundle requires --release-bundle")
    if args.release_bundle and any([args.runtime, args.xray, args.xray_test, args.cluster, args.reboot, args.hy2_test, args.mieru_test, args.combined, args.mieru_cluster, args.vless_cluster, args.cascade, args.cascade_proto]):
        parser.error("--release-bundle requires a dedicated scenario")
    if not re.fullmatch("[a-fA-F0-9]{128}", args.sha512) or args.timeout <= 0:
        parser.error("require 128 hex digits for SHA-512 and positive timeout")
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(143))
    try:
        with tempfile.TemporaryDirectory(prefix="avari-lab-") as tmp:
            return run(args, Path(tmp))
    except (OSError, ValueError, subprocess.SubprocessError) as err:
        print(f"lab: {err}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
