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
            "/healthz": 204,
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
        for name in ("avari-node", "avari-runtime", "avari-collector", "avari-probe", "avari-auth", "avari-bot", "avari-cluster-updater"):
            (self.bundle / name).write_bytes(("synthetic-" + name).encode())
        sums = "".join(f"{sha256(self.bundle / n)}  {n}\n" for n in sorted(p.name for p in self.bundle.iterdir()))
        (self.bundle / "SHA256SUMS").write_text(sums)

    def run_script(self, name, *args, check=True, env=None):
        return subprocess.run(
            ["sh", str(SCRIPTS / name), *args],
            check=check,
            text=True,
            capture_output=True,
            env=env,
        )

    def test_role_aware_activation_without_and_with_collector(self):
        fakebin = self.tmp / "fakebin"
        fakebin.mkdir()
        log = self.tmp / "systemctl.log"
        systemctl = fakebin / "systemctl"
        systemctl.write_text("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$SYSTEMCTL_LOG\"\nexit 0\n")
        os.chmod(systemctl, 0o755)
        env = {**os.environ, "PATH": f"{fakebin}:{os.environ.get('PATH', '')}", "SYSTEMCTL_LOG": str(log)}

        # Node without Collector/Probe configs: core units only.
        root_nc = self.tmp / "root-no-collector"
        out = self.run_script(
            "deploy.sh", "--version", self.version, "--bundle", str(self.bundle),
            "--root", str(root_nc), "--activate", env=env,
        )
        self.assertIn("activating services: avari-runtime.service avari-node.service", out.stderr)
        calls = log.read_text().splitlines()
        restart = [line for line in calls if line.startswith("restart ")]
        self.assertTrue(restart, calls)
        self.assertIn("avari-runtime.service", restart[-1])
        self.assertIn("avari-node.service", restart[-1])
        self.assertNotIn("avari-collector.service", restart[-1])
        self.assertNotIn("avari-probe.service", restart[-1])

        # Dry-run reports the planned role-aware activation and does not call systemctl.
        before = log.read_text()
        out = self.run_script(
            "deploy.sh", "--version", self.version, "--bundle", str(self.bundle),
            "--root", str(root_nc), "--activate", "--dry-run", env=env,
        )
        self.assertIn("DRY-RUN activate services: avari-runtime.service avari-node.service", out.stderr)
        self.assertNotIn("avari-collector.service", out.stderr.split("DRY-RUN activate services:", 1)[1].splitlines()[0])
        self.assertEqual(log.read_text(), before)

        # Upgrade --activate on the same node restarts only core units.
        compat = self.tmp / "compat-rc2.json"
        compat.write_text(json.dumps({
            "schema": 1,
            "node_storage_schema": 10,
            "accepted_pairs": [
                {"from": self.version, "to": "0.1.0-rc.2", "upgrade": "verified", "rollback": "not-verified"}
            ],
        }))
        log.write_text("")
        self.run_script(
            "upgrade.sh", "--from", self.version, "--to", "0.1.0-rc.2",
            "--bundle", str(self.bundle), "--compat", str(compat),
            "--root", str(root_nc), "--activate", env=env,
        )
        restart = [line for line in log.read_text().splitlines() if line.startswith("restart ")]
        self.assertTrue(restart)
        self.assertNotIn("avari-collector.service", restart[-1])
        self.assertNotIn("avari-probe.service", restart[-1])

        # Rollback --activate is role-aware as well.
        root_rb = self.tmp / "root-rollback"
        self.run_script(
            "deploy.sh", "--version", self.version, "--bundle", str(self.bundle),
            "--root", str(root_rb), "--no-systemd",
        )
        log.write_text("")
        out = self.run_script(
            "rollback.sh", "--from", self.version, "--to", self.version,
            "--root", str(root_rb), "--activate", env=env,
        )
        self.assertIn("rolled back", out.stderr)
        restart = [line for line in log.read_text().splitlines() if line.startswith("restart ")]
        self.assertNotIn("avari-collector.service", restart[-1])

        # Full node with Collector and Probe configs restarts all four units (default behavior).
        root_full = self.tmp / "root-full"
        (root_full / "etc/avari-collector").mkdir(parents=True)
        (root_full / "etc/avari-probe").mkdir(parents=True)
        (root_full / "etc/avari-collector/collector.env").write_text("AVARI_COLLECTOR_ARGS=-listen 127.0.0.1:8091\n")
        (root_full / "etc/avari-probe/probe.env").write_text("AVARI_PROBE_ARGS=-id p\n")
        log.write_text("")
        out = self.run_script(
            "deploy.sh", "--version", self.version, "--bundle", str(self.bundle),
            "--root", str(root_full), "--activate", env=env,
        )
        self.assertIn("avari-collector.service", out.stderr)
        restart = [line for line in log.read_text().splitlines() if line.startswith("restart ")]
        for unit in ("avari-runtime.service", "avari-node.service", "avari-collector.service", "avari-probe.service"):
            self.assertIn(unit, restart[-1])

    def test_docs_nginx_and_os_deviation_and_direct_protocols(self):
        runbook = (ROOT / "_docs/development/release/e08-deployment-runbook.md").read_text()
        self.assertIn("listen 443 ssl http2;", runbook)
        self.assertNotIn("    http2 on;", runbook)
        self.assertIn("Ubuntu 24.04", runbook)
        self.assertIn("Debian 13", runbook)
        self.assertIn("-hy2-cert", runbook)
        self.assertIn("VLESS + REALITY временно отключён", runbook)
        self.assertNotIn("-vless-key", runbook)
        self.assertIn("8443/udp", runbook)
        self.assertNotIn("8445/tcp", runbook)
        self.assertIn("tcp dport 22 accept", runbook)
        self.assertNotIn("ip saddr @admin_ips tcp dport 22 accept", runbook)
        example = (ROOT / "backend/packaging/release/runtime.env.example").read_text()
        active = [line for line in example.splitlines() if line.startswith("AVARI_RUNTIME_ARGS=")]
        self.assertTrue(active)
        self.assertNotIn("-hy2-", active[-1])
        self.assertNotIn("-vless-", active[-1])
        self.assertNotIn("-vless-", example)
        self.assertIn("-mieru-service-auth-file", runbook)
        backup = (ROOT / "backend/cmd/avari-backup/README.md").read_text()
        self.assertIn("same-host", backup)
        self.assertIn("карантин", backup)
        self.assertIn("перевыпуск", backup)

    def test_maintenance_resume_waits_for_runtime_readiness(self):
        script = (ROOT / "backend/packaging/systemd/maintenance").read_text()
        self.assertIn("AVARI_RUNTIME_READY_TIMEOUT", script)
        self.assertIn("[ -S \"$socket\" ]", script)
        self.assertIn("runtime unavailable", script)
        self.assertIn("exit 1", script)
        # node-paused must only be removed after successful verification.
        remove = script.index("rmdir node-paused")
        self.assertLess(script.index("verified=1"), remove)
        self.assertIn("runtime did not become ready within", script)

    def test_runtime_unit_check_legacy_runs_with_privilege_prefix(self):
        unit = (ROOT / "backend/packaging/systemd/avari-runtime.service").read_text()
        self.assertIn("ExecCondition=+/usr/local/libexec/avari/check-legacy", unit)
        self.assertIn("CapabilityBoundingSet=CAP_NET_ADMIN CAP_CHOWN CAP_NET_BIND_SERVICE\n", unit)
        self.assertNotIn("CAP_DAC_READ_SEARCH", unit)
        # Verify check-legacy logic still requires a persistent mask and inactive state.
        fakebin = self.tmp / "fakebin"
        fakebin.mkdir()
        (fakebin / "readlink").write_text("#!/bin/sh\necho /dev/null\n")
        (fakebin / "systemctl").write_text("#!/bin/sh\ncase \"$*\" in *LoadState*) echo \"$FAKE_LOAD\" ;; *ActiveState*) echo \"$FAKE_ACTIVE\" ;; esac\n")
        os.chmod(fakebin / "readlink", 0o755)
        os.chmod(fakebin / "systemctl", 0o755)
        script = ROOT / "backend/packaging/systemd/check-legacy"
        env = {**os.environ, "PATH": f"{fakebin}:/usr/bin:/bin", "FAKE_LOAD": "masked", "FAKE_ACTIVE": "inactive"}
        ok = subprocess.run(["sh", str(script)], env=env, capture_output=True, text=True)
        self.assertEqual(ok.returncode, 0, ok.stderr)
        active_env = {**env, "FAKE_ACTIVE": "active"}
        active = subprocess.run(["sh", str(script)], env=active_env, capture_output=True, text=True)
        self.assertNotEqual(active.returncode, 0)
        loaded_env = {**env, "FAKE_LOAD": "loaded"}
        loaded = subprocess.run(["sh", str(script)], env=loaded_env, capture_output=True, text=True)
        self.assertNotEqual(loaded.returncode, 0)
        self.assertIn("persistently masked", active.stderr + loaded.stderr)

    def test_compat_matrix_shape(self):
        m = json.loads(COMPAT.read_text())
        self.assertEqual(m["schema"], 1)
        self.assertEqual(m["node_storage_schema"], 10)
        self.assertIn("awg", m["protocols"]["direct"])
        self.assertIn("hy2", m["protocols"]["direct"])
        self.assertIn("mieru", m["protocols"]["direct"])
        self.assertNotIn("vless+reality", m["protocols"]["direct"])
        self.assertIn("mieru", m["protocols"]["double_hop"])
        release = m["release"]
        self.assertTrue(any(
            p["to"] == release and p["upgrade"] in ("verified", "verified-synthetic")
            for p in m["accepted_pairs"]
        ))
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
        for name in ("avari-node", "avari-runtime", "avari-collector", "avari-probe", "avari-bot", "avari-cluster-updater"):
            self.assertTrue((root / "usr/local/libexec/avari/releases" / self.version / name).is_file())
        for unit in ("avari-node.service", "avari-runtime.service", "avari-collector.service", "avari-probe.service", "avari-auth.service", "avari-bot.service", "avari-cluster-updater.service", "avari-cluster-updater.timer"):
            self.assertTrue((root / "etc/systemd/system" / unit).is_file())
        updater_unit = (root / "etc/systemd/system/avari-cluster-updater.service").read_text()
        self.assertIn("avari-cluster-updater check", updater_unit)
        self.assertNotIn("avari-cluster-updater apply", updater_unit)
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
        release = json.loads(COMPAT.read_text())["release"]
        channel = "rc" if "-" in release else "stable"
        res = subprocess.run(
            [sys.executable, "-B", str(script), "--version", release, "--channel", channel,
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
            [sys.executable, "-B", str(script), "--version", release,
             "--channel", "rc" if channel == "stable" else "stable"],
            text=True, capture_output=True,
        )
        self.assertNotEqual(wrong_channel.returncode, 0)

        missing_secret = subprocess.run(
            [sys.executable, "-B", str(script), "--version", release,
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
                {"from": "0.1.0-rc.8", "to": "0.1.0-rc.9", "upgrade": "verified", "rollback": "not-verified"}
            ],
        }))
        root = self.tmp / "root"
        out = self.run_script(
            "upgrade.sh", "--from", "0.1.0-rc.8", "--to", "0.1.0-rc.9",
            "--bundle", str(self.bundle), "--compat", str(compat), "--root", str(root), "--dry-run",
        )
        self.assertIn("DRY-RUN", out.stderr)
        res = self.run_script(
            "upgrade.sh", "--from", "0.1.0-rc.8", "--to", "0.1.0-rc.9",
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

    def test_check_config_exit_mieru_requires_service_auth(self):
        env = self.tmp / "runtime-mieru.env"
        env.write_text('AVARI_RUNTIME_ARGS="-owner b -mieru-listen 127.0.0.1:24445 -mieru-endpoint 127.0.0.1:24445"\n')
        os.chmod(env, 0o600)
        bad = self.run_script("check-config.sh", "--runtime-env", str(env), "--node-role", "web-mirror,exit", check=False)
        self.assertNotEqual(bad.returncode, 0)
        self.assertIn("mieru-service-auth-file", bad.stderr)
        # Web-only node with a Mieru listener is not classified as Exit here.
        ok_web = self.run_script("check-config.sh", "--runtime-env", str(env), "--node-role", "web-mirror")
        self.assertIn("config check passed", ok_web.stderr)
        env.write_text('AVARI_RUNTIME_ARGS="-owner b -mieru-listen 127.0.0.1:24445 -mieru-endpoint 127.0.0.1:24445 -mieru-service-auth-file /etc/avari-runtime/mieru-service-auth.json"\n')
        os.chmod(env, 0o600)
        ok_exit = self.run_script("check-config.sh", "--runtime-env", str(env), "--node-role", "web-mirror,exit")
        self.assertIn("config check passed", ok_exit.stderr)
        unknown = self.run_script("check-config.sh", "--runtime-env", str(env), "--node-role", "unknown", check=False)
        self.assertNotEqual(unknown.returncode, 0)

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
