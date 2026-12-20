"""Offline checks for the AmneziaWG guest builder."""
import contextlib
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import awg
import build
import run


class AwgTests(unittest.TestCase):
    def test_pins(self):
        packages = json.loads(Path(awg.__file__).with_name("awg-packages.json").read_text())
        self.assertIn("pool/updates/main/l/linux/linux-headers-6.12.122+deb13-arm64_6.12.122-1_arm64.deb", packages)
        for path, digest in packages.items():
            self.assertRegex(path, r"^pool/(updates/)?main/[a-z0-9]+/[a-z0-9.+-]+/[a-z0-9.+~-]+_[a-z0-9.+~-]+_(arm64|all)\.deb$")
            self.assertRegex(digest, r"^[a-f0-9]{64}$")
        for url, digest in awg.SOURCES.values():
            self.assertRegex(url, r"^https://codeload\.github\.com/amnezia-vpn/[a-z-]+/tar.gz/[a-f0-9]{40}$")
            self.assertRegex(digest, r"^[a-f0-9]{64}$")

    def test_no_partial_output(self):
        def prepare(work, image, expected):
            (work / "disk.qcow2").write_bytes(b"synthetic")
        with tempfile.TemporaryDirectory() as tmp:
            dest = Path(tmp) / "output"
            for missing in ("amneziawg", "awg_tools", None):
                rows = [name + (" UNAVAILABLE" if name == missing else " OK") for name in run.CHECKS]
                probe = subprocess.CompletedProcess([], 2 if missing else 0, "\n".join(rows), "")
                with patch.object(sys, "argv", ["awg", "base", "--sha512", "a"*128, "--output", str(dest)]), \
                        patch.object(build.signal, "signal"), patch.object(subprocess, "run", return_value=probe), \
                        contextlib.redirect_stderr(io.StringIO()), contextlib.redirect_stdout(io.StringIO()):
                    self.assertEqual(build.main(prepare, require_awg=True), 1 if missing else 0)
                self.assertEqual(dest.exists(), not missing)
            self.assertEqual(dest.stat().st_mode & 0o777, 0o600)
