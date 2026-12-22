#!/usr/bin/env python3
import json, os, shutil, subprocess, sys, time
BASE = "/private/tmp/avari-ubuntu"
FIRMWARE = "/opt/homebrew/share/qemu"

def main():
    run_id = sys.argv[1]
    run = os.path.join(BASE, "runs", run_id)
    meta = json.load(open(run + "/meta.json"))
    arch = meta["arch"]
    cmd = []
    if arch == "arm64":
        shutil.copyfile(FIRMWARE + "/edk2-aarch64-vars.fd", run + "/vars.fd")
        cmd = [
            "/opt/homebrew/bin/qemu-system-aarch64", "-machine", "virt", "-accel", "hvf", "-cpu", "host",
            "-smp", str(meta["smp"]), "-m", str(meta["mem"]),
            "-display", "none", "-monitor", "none", "-serial", "file:serial.log", "-no-reboot",
            "-drive", f"if=pflash,format=raw,readonly=on,file={FIRMWARE}/edk2-aarch64-code.fd",
            "-drive", "if=pflash,format=raw,file=vars.fd",
            "-drive", "if=virtio,format=qcow2,file=disk.qcow2",
            "-drive", "if=virtio,format=raw,readonly=on,file=seed.iso",
            "-netdev", f"user,id=n0,hostfwd=tcp:127.0.0.1:{meta['ssh_port']}-:22",
            "-device", "virtio-net-device,netdev=n0",
        ]
    else:
        cmd = [
            "/opt/homebrew/bin/qemu-system-x86_64", "-machine", "q35", "-accel", "tcg,thread=multi",
            "-cpu", "max", "-smp", str(meta["smp"]), "-m", str(meta["mem"]),
            "-display", "none", "-monitor", "none", "-serial", "file:serial.log", "-no-reboot",
            "-drive", "if=virtio,format=qcow2,file=disk.qcow2",
            "-drive", "if=virtio,format=raw,readonly=on,file=seed.iso",
            "-netdev", f"user,id=n0,hostfwd=tcp:127.0.0.1:{meta['ssh_port']}-:22",
            "-device", "virtio-net-pci,netdev=n0",
        ]
    open(run + "/qemu.log", "w").write(" ".join(cmd) + "\n")
    t0 = time.time()
    with open(run + "/qemu.log", "a") as log:
        p = subprocess.Popen(cmd, cwd=run, stdout=log, stderr=subprocess.STDOUT)
        rc = None
        try:
            rc = p.wait(timeout=meta["timeout"])
            log.write(f"\nQEMU_EXIT={rc} elapsed={int(time.time()-t0)}s\n")
        except subprocess.TimeoutExpired:
            p.terminate()
            try:
                p.wait(timeout=20)
            except subprocess.TimeoutExpired:
                p.kill(); p.wait()
            log.write(f"\nQEMU_TIMEOUT elapsed={int(time.time()-t0)}s\n")
            sys.exit(124)
    print(f"qemu finished rc={rc} elapsed={int(time.time()-t0)}s")

if __name__ == "__main__":
    main()
