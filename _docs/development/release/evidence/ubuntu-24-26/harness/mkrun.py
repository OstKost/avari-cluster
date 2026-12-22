#!/usr/bin/env python3
import argparse, json, os, shutil, subprocess, sys, time
BASE = "/private/tmp/avari-ubuntu"
REPO = "/Users/ostkost/orca/workspaces/avari-cluster/Ubuntu-Check"
MANIFEST = json.load(open(BASE + "/release/release-manifest.json"))
SHAS = {a["arch"]: a["sha256"] for a in MANIFEST["artifacts"]}

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--run-id", required=True)
    ap.add_argument("--osrel", required=True, choices=["24.04", "26.04"])
    ap.add_argument("--arch", required=True, choices=["amd64", "arm64"])
    ap.add_argument("--provision", default="baseline")
    ap.add_argument("--do-apply", action="store_true")
    ap.add_argument("--ssh-port", type=int, required=True)
    ap.add_argument("--mem", type=int, default=4096)
    ap.add_argument("--smp", type=int, default=4)
    ap.add_argument("--timeout", type=int, default=1800)
    ap.add_argument("--disk-size", default="12G")
    args = ap.parse_args()
    run = os.path.join(BASE, "runs", args.run_id)
    if os.path.exists(run):
        shutil.rmtree(run)
    os.makedirs(run)
    img = f"{BASE}/images/ubuntu-{args.osrel}-server-cloudimg-{args.arch}.img"
    if not os.path.isfile(img):
        sys.exit("missing image " + img)
    subprocess.run(["qemu-img", "create", "-f", "qcow2", "-F", "qcow2", "-b", img, run + "/disk.qcow2", args.disk_size], check=True)
    seed = os.path.join(run, "seed")
    os.makedirs(seed)
    pub = open(BASE + "/harness/id_ed25519.pub").read().strip()
    instance_id = "avari-" + args.run_id.replace("-", "")[:24] + time.strftime("%H%M%S")
    open(seed + "/meta-data", "w").write(f"instance-id: {instance_id}\nlocal-hostname: avari-{args.run_id}\n")
    userdata = f"""#cloud-config
hostname: avari-{args.run_id}
manage_etc_hosts: true
ssh_authorized_keys:
  - {pub}
runcmd:
  - [ sh, -c, "mkdir -p /mnt/seed; mount -t iso9660 -o ro /dev/disk/by-label/cidata /mnt/seed; systemctl disable --now systemd-resolved >/dev/null 2>&1 || true; rm -f /etc/resolv.conf; printf 'nameserver 8.8.8.8\\nnameserver 1.1.1.1\\n' > /etc/resolv.conf; bash /mnt/seed/provision.sh > /root/provision.out 2>&1" ]
"""
    open(seed + "/user-data", "w").write(userdata)
    env = {
        "RUN_ID": args.run_id,
        "ARCH": args.arch,
        "OSREL": args.osrel,
        "REL": "0.1.0-rc.1",
        "EXPECTED_SHA": SHAS[args.arch],
        "DO_APPLY": "1" if args.do_apply else "0",
    }
    prov = args.provision
    if prov == "upgrade":
        import hashlib
        rc0_path = BASE + "/assets/" + f"rc0-{args.arch}.tar.gz"
        env["RC0_SHA"] = hashlib.sha256(open(rc0_path, "rb").read()).hexdigest()
    with open(seed + "/env", "w") as f:
        for k, v in env.items():
            f.write(f"{k}='{v}'\n")
    src_prov = os.path.join(BASE, "harness", f"provision-{prov}.sh" if prov != "baseline" else "provision.sh")
    shutil.copyfile(src_prov, seed + "/provision.sh")
    replay_name = f"replay-{args.arch}" if prov != "upgrade" else f"replay-rc0-{args.arch}"
    if prov == "upgrade" and not os.path.exists(BASE + "/assets/" + replay_name):
        replay_name = f"replay-{args.arch}"
    shutil.copyfile(BASE + "/assets/" + replay_name, seed + "/replay")
    shutil.copytree(REPO + "/backend/scripts/release", seed + "/scripts/release")
    shutil.copytree(REPO + "/backend/packaging", seed + "/packaging")
    shutil.copyfile("/Users/ostkost/.config/avari-release/avari-release-public-key.pem", seed + "/public-key.pem")
    # Optional extra asset archives for upgrade runs.
    if prov == "upgrade":
        for name in (f"rc0-{args.arch}.tar.gz",):
            shutil.copyfile(BASE + "/assets/" + name, seed + "/" + name)
    subprocess.run(["hdiutil", "makehybrid", "-quiet", "-iso", "-joliet", "-default-volume-name", "cidata", "-o", run + "/seed.iso", seed], check=True, timeout=120)
    meta = {
        "run_id": args.run_id, "osrel": args.osrel, "arch": args.arch,
        "provision": prov, "image": img, "ssh_port": args.ssh_port,
        "mem": args.mem, "smp": args.smp, "timeout": args.timeout,
        "created": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
        "env": env,
    }
    json.dump(meta, open(run + "/meta.json", "w"), indent=2)
    os.makedirs(os.path.join(BASE, "evidence", args.run_id), exist_ok=True)
    print(run)

if __name__ == "__main__":
    main()
