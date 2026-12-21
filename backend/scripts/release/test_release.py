#!/usr/bin/env python3
import hashlib
import json
import os
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
SCRIPTS = ROOT / "backend" / "scripts" / "release"
COMPAT = ROOT / "backend" / "packaging" / "release" / "compat.json"


def sha256(path: Path) -> str:
    h = hashlib.sha256()
    h.update(path.read_bytes())
    return h.hexdigest()


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        codes = {
            "/live": 204,
            "/ready": 204,
            "/ready/runtime": 204,
            "/api/v1/node": 200,
            "/healthz": 204,
            "/readyz": 204,
            "/api/v1/monitoring/status": 200,
        }
        self.send_response(codes.get(self.path, 404))
        self.end_headers()

    def log_message(self, *args):
        pass


class ReleaseScriptsTest(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp(prefix="avari-release-"))
        self.addCleanup(lambda: shutil.rmtree(self.tmp, ignore_errors=True))
        self.bundle = self.tmp / "bundle"
        self.bundle.mkdir()
        self.version = "0.1.0-rc.1"
        for name in ("avari-node", "avari-runtime", "avari-collector", "avari-probe", "avari-auth", "avari-cluster-updater"):
            (self.bundle / name).write_bytes(("synthetic-" + name).encode())
        sums = "".join(f"{sha256(self.bundle / n)}  {n}\n" for n in sorted(p.name for p in self.bundle.iterdir()))
        (self.bundle / "SHA256SUMS").write_text(sums)

    def run_script(self, name, *args, check=True):
        return subprocess.run(
            ["sh", str(SCRIPTS / name), *args],
            check=check,
            text=True,
            capture_output=True,
        )

    def test_compat_matrix_shape(self):
        m = json.loads(COMPAT.read_text())
        self.assertEqual(m["schema"], 1)
        self.assertEqual(m["node_storage_schema"], 10)
        self.assertIn("awg", m["protocols"]["direct"])
        self.assertIn("mieru", m["protocols"]["double_hop"])
        self.assertTrue(any(p["from"] == self.version and p["to"] == self.version for p in m["accepted_pairs"]))
        self.assertTrue(any(p["from"] == "0.1.0-rc.0" and p["to"] == "0.1.0-rc.1" and p["upgrade"] == "verified" for p in m["accepted_pairs"]))

    def test_deploy_and_rollback_isolated_root(self):
        root = self.tmp / "root"
        out = self.run_script(
            "deploy.sh", "--version", self.version, "--bundle", str(self.bundle),
            "--root", str(root), "--no-systemd",
        )
        self.assertIn("deployed version=", out.stderr)
        current = root / "usr/local/libexec/avari/current"
        self.assertTrue(current.is_symlink())
        self.assertEqual(os.readlink(current), "releases/" + self.version)
        for name in ("avari-node", "avari-runtime", "avari-collector", "avari-probe", "avari-cluster-updater"):
            self.assertTrue((root / "usr/local/libexec/avari/releases" / self.version / name).is_file())
        for unit in ("avari-node.service", "avari-runtime.service", "avari-collector.service", "avari-probe.service", "avari-cluster-updater.service", "avari-cluster-updater.timer"):
            self.assertTrue((root / "etc/systemd/system" / unit).is_file())
        self.assertTrue((root / "usr/local/libexec/avari/avari-cluster-updater").is_symlink())
        # Dry-run plan must not mutate anything.
        out = self.run_script(
            "deploy.sh", "--version", "0.1.0-rc.2", "--bundle", str(self.bundle),
            "--root", str(root), "--dry-run",
        )
        self.assertIn("DRY-RUN", out.stderr)
        # Deploying a second version must switch the current symlink itself.
        second = self.tmp / "bundle2"
        shutil.copytree(self.bundle, second)
        (second / "avari-node").write_bytes(b"synthetic-avari-node-v2")
        sums = "".join(f"{sha256(second / n)}  {n}\n" for n in sorted(p.name for p in second.iterdir() if p.name != "SHA256SUMS"))
        (second / "SHA256SUMS").write_text(sums)
        out = self.run_script(
            "deploy.sh", "--version", "0.1.0-rc.2", "--bundle", str(second),
            "--root", str(root), "--no-systemd",
        )
        self.assertEqual(os.readlink(current), "releases/0.1.0-rc.2")
        # Rollback to the accepted pair switches the symlink back.
        out = self.run_script("rollback.sh", "--from", self.version, "--to", self.version, "--root", str(root))
        self.assertIn("rolled back", out.stderr)
        self.assertEqual(os.readlink(current), "releases/" + self.version)
        # Unknown pair is rejected.
        bad = self.run_script("rollback.sh", "--from", "0.1.0-rc.1", "--to", "9.9.9", "--root", str(root), check=False)
        self.assertNotEqual(bad.returncode, 0)

    def test_release_preflight_checks_compat_and_prints_owner_actions(self):
        script = SCRIPTS / "release_preflight.py"
        summary = self.tmp / "summary.md"
        res = subprocess.run(
            [sys.executable, "-B", str(script), "--version", self.version, "--channel", "rc",
             "--summary", str(summary)],
            text=True, capture_output=True,
        )
        self.assertEqual(res.returncode, 0, res.stderr)
        self.assertIn("PREFLIGHT OK", res.stdout)
        text = summary.read_text()
        self.assertIn("Owner actions", text)
        self.assertIn("AVARI_RELEASE_SIGNING_KEY", text)
        self.assertIn("public key", text.lower())

        bad = subprocess.run(
            [sys.executable, "-B", str(script), "--version", "9.9.9", "--channel", "stable"],
            text=True, capture_output=True,
        )
        self.assertNotEqual(bad.returncode, 0)
        self.assertIn("compat.json", bad.stderr)

        wrong_channel = subprocess.run(
            [sys.executable, "-B", str(script), "--version", self.version, "--channel", "stable"],
            text=True, capture_output=True,
        )
        self.assertNotEqual(wrong_channel.returncode, 0)

        missing_secret = subprocess.run(
            [sys.executable, "-B", str(script), "--version", self.version,
             "--require-signing-key"],
            text=True, capture_output=True,
            env={k: v for k, v in os.environ.items() if k != "AVARI_RELEASE_SIGNING_KEY"},
        )
        self.assertNotEqual(missing_secret.returncode, 0)
        self.assertIn("AVARI_RELEASE_SIGNING_KEY", missing_secret.stderr)

    def test_upgrade_accepts_explicit_compat_matrix(self):
        compat = self.tmp / "compat.json"
        compat.write_text(json.dumps({
            "schema": 1,
            "node_storage_schema": 9,
            "accepted_pairs": [
                {"from": "0.1.0-rc.1", "to": "0.1.0-rc.2", "upgrade": "verified", "rollback": "not-verified"}
            ],
        }))
        root = self.tmp / "root"
        out = self.run_script(
            "upgrade.sh", "--from", "0.1.0-rc.1", "--to", "0.1.0-rc.2",
            "--bundle", str(self.bundle), "--compat", str(compat), "--root", str(root), "--dry-run",
        )
        self.assertIn("DRY-RUN", out.stderr)
        res = self.run_script(
            "upgrade.sh", "--from", "0.1.0-rc.1", "--to", "0.1.0-rc.2",
            "--bundle", str(self.bundle), "--root", str(root), "--dry-run", check=False,
        )
        self.assertNotEqual(res.returncode, 0)

    def test_deploy_rejects_hash_mismatch_and_traversal(self):
        bad = self.tmp / "badbundle"
        shutil.copytree(self.bundle, bad)
        (bad / "avari-node").write_bytes(b"tampered")
        res = self.run_script("deploy.sh", "--version", self.version, "--bundle", str(bad), "--dry-run", check=False)
        self.assertNotEqual(res.returncode, 0)
        self.assertIn("sha256 mismatch", res.stderr)
        (bad / "SHA256SUMS").write_text("0" * 64 + "  ../evil\n")
        res = self.run_script("deploy.sh", "--version", self.version, "--bundle", str(bad), "--dry-run", check=False)
        self.assertNotEqual(res.returncode, 0)

    def test_check_config_permissions_and_secret_literal(self):
        cfg = self.tmp / "node.json"
        cfg.write_text(json.dumps({
            "Cluster": "lab", "Node": "node-a", "DataDir": "/var/lib/avari-node",
            "HTTPS": "127.0.0.1:8443", "GRPC": "127.0.0.1:9443", "Socket": "/run/avari-runtime/runtime.sock",
            "Certificate": "/etc/a/cert", "TLSKey": "/etc/a/key", "PeerCA": "/etc/a/ca",
            "OperatorCA": "/etc/a/oca", "OperatorCert": "/etc/a/oc", "SigningKey": "/etc/a/sign", "Root": "AA==",
        }))
        os.chmod(cfg, 0o600)
        env = self.tmp / "runtime.env"
        env.write_text("AVARI_RUNTIME_ARGS=-listen /run/a\n")
        os.chmod(env, 0o600)
        out = self.run_script("check-config.sh", "--node-config", str(cfg), "--runtime-env", str(env))
        self.assertIn("config check passed", out.stderr)
        os.chmod(cfg, 0o644)
        res = self.run_script("check-config.sh", "--node-config", str(cfg), check=False)
        self.assertNotEqual(res.returncode, 0)
        os.chmod(cfg, 0o600)
        env.write_text("AVARI_RUNTIME_ARGS=-x\nBOT_TOKEN=123:secret\n")
        res = self.run_script("check-config.sh", "--runtime-env", str(env), check=False)
        self.assertNotEqual(res.returncode, 0)

    def test_smoke_and_measure_against_local_http(self):
        server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        self.addCleanup(server.shutdown)
        self.addCleanup(server.server_close)
        url = f"http://127.0.0.1:{server.server_address[1]}"
        token = self.tmp / "api-token"
        token.write_text("synthetic-api-token")
        out = self.run_script(
            "smoke.sh", "--node-url", url, "--collector-url", url, "--api-token-file", str(token),
        )
        self.assertIn("PASS", out.stdout)
        measured = self.tmp / "measure.json"
        out = self.run_script(
            "measure.sh", "--target-url", url + "/api/v1/node", "--duration", "2", "--interval", "1", "--out", str(measured),
        )
        data = json.loads(out.stdout)
        self.assertEqual(data["availability_percent"], 100.0)
        self.assertGreaterEqual(data["samples"], 1)
        self.assertTrue(measured.is_file())


if __name__ == "__main__":
    unittest.main()
