import contextlib
import hashlib
import io
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import run


class LabTests(unittest.TestCase):
    def test_usage(self):
        for args in ([], ["--sha512", "abc"], ["--sha512", "a"*128, "--timeout", "0"]):
            result = subprocess.run([sys.executable, "-B", run.__file__, "missing", *args],
                                    capture_output=True)
            self.assertEqual(result.returncode, 2)

    def test_invalid_images(self):
        with tempfile.TemporaryDirectory() as tmp:
            src = Path(tmp) / "image"
            dst = Path(tmp) / "copy"
            for change in (None, 0, 15, 79):
                data = bytearray(b"QFI\xfb\0\0\0\3" + bytes(96))
                if change is not None:
                    data[change] = 4
                src.write_bytes(data)
                sha = hashlib.sha512(data).hexdigest() if change is not None else "0"*128
                with self.assertRaises(ValueError):
                    run.copy_image(src, dst, sha)
                self.assertEqual(src.read_bytes(), data)
                dst.unlink()

    def test_direct_report(self):
        ok = b"AVARI_DIRECT OK\r\n"
        fail = b"AVARI_DIRECT FAILED 91\n"
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(run.direct_report(ok), 0)
            for raw in (b"", fail, fail + ok, ok + ok, ok + fail):
                with self.assertRaises(ValueError):
                    run.direct_report(raw)

    def test_reboot_report(self):
        ready = b"AVARI_DIRECT SAVED\r\n"
        resumed = b"AVARI_DIRECT RESTORED\r\n"
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(run.direct_report(ready, "SAVED"), 0)
            self.assertEqual(run.direct_report(resumed, "RESTORED"), 0)
            for raw in (ready, ready+resumed, resumed+resumed, b"AVARI_DIRECT OK\n"):
                with self.assertRaises(ValueError):
                    run.direct_report(raw, "RESTORED")

    def test_reboot_requires_service_binaries(self):
        for args in (["--reboot"], ["--service-bin", "bin"]):
            result = subprocess.run([sys.executable, "-B", run.__file__, "missing",
                                     "--sha512", "a"*128, "--runtime", "rt", *args], capture_output=True)
            self.assertEqual(result.returncode, 2)
            self.assertIn(b"--service-bin and --reboot", result.stderr)

    def test_cluster_is_distinct(self):
        for args in (["--cluster", "bin"], ["--cluster", "bin", "--runtime", "rt", "--reboot"]):
            result = subprocess.run([sys.executable, "-B", run.__file__, "missing",
                                     "--sha512", "a"*128, *args], capture_output=True)
            self.assertEqual(result.returncode, 2)
            self.assertIn(b"--cluster requires", result.stderr)
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(run.direct_report(b"AVARI_DIRECT CLUSTER\n", "CLUSTER"), 0)
            for marker in (b"OK", b"RESTORED", b"SAVED"):
                with self.assertRaises(ValueError):
                    run.direct_report(b"AVARI_DIRECT " + marker, "CLUSTER")

    def test_hy2_mode(self):
        for args in ([], ["--runtime", "rt", "--cluster", "bin"], ["--runtime", "rt", "--reboot"]):
            result = subprocess.run([sys.executable, "-B", run.__file__, "missing",
                                     "--sha512", "a"*128, "--hy2-test", "test", *args], capture_output=True)
            self.assertEqual(result.returncode, 2)
            self.assertIn(b"--hy2-test requires", result.stderr)
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(run.direct_report(b"AVARI_DIRECT HY2\n", "HY2"), 0)
            with self.assertRaises(ValueError):
                run.direct_report(b"AVARI_DIRECT OK\n", "HY2")

    def test_combined_requires_cluster_and_own_marker(self):
        result = subprocess.run([sys.executable, "-B", run.__file__, "missing",
                                 "--sha512", "a"*128, "--runtime", "rt", "--combined"],
                                capture_output=True)
        self.assertEqual(result.returncode, 2)
        self.assertIn(b"--combined requires", result.stderr)
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(run.direct_report(b"AVARI_DIRECT COMBINED\n", "COMBINED"), 0)
            for marker in (b"OK", b"HY2", b"CLUSTER"):
                with self.assertRaises(ValueError):
                    run.direct_report(b"AVARI_DIRECT " + marker, "COMBINED")

    def test_xray_failure_report_is_redacted(self):
        serial = (b"--- FAIL: TestXraySessions\ncore_test.go:129\n"
                  b"core_test.go:130 private data\nAVARI_DIRECT FAILED 26\n")
        with contextlib.redirect_stdout(io.StringIO()) as out:
            with self.assertRaises(ValueError):
                run.direct_report(serial, "XRAY")
        self.assertEqual(out.getvalue().splitlines(),
                         ["--- FAIL: TestXraySessions", "core_test.go:129", "AVARI_DIRECT FAILED 26"])

    def test_xray_scenario(self):
        for args in (["--xray", "x"], ["--xray-test", "t"],
                     ["--xray", "x", "--xray-test", "t", "--runtime", "rt", "--reboot"]):
            result = subprocess.run([sys.executable, "-B", run.__file__, "missing",
                                     "--sha512", "a"*128, *args], capture_output=True)
            self.assertEqual(result.returncode, 2)
            self.assertIn(b"--xray and --xray-test", result.stderr)
        with contextlib.redirect_stdout(io.StringIO()) as out:
            self.assertEqual(run.direct_report(b"AVARI_DIRECT XRAY\n", "XRAY"), 0)
            self.assertEqual(out.getvalue(), "Xray Direct OK\n")
            with self.assertRaises(ValueError):
                run.direct_report(b"AVARI_DIRECT OK\n", "XRAY")

    def test_mieru_requires_dedicated_scenario(self):
        for args in ([], ["--runtime","rt","--hy2-test","ht"], ["--runtime","rt","--reboot"], ["--runtime","rt","--cluster","bin"]):
            result = subprocess.run([sys.executable, "-B", run.__file__, "missing",
                                     "--sha512", "a"*128, "--mieru-test", "test", *args], capture_output=True)
            self.assertEqual(result.returncode, 2)
            self.assertIn(b"--mieru-test requires", result.stderr)
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(run.direct_report(b"AVARI_DIRECT MIERU\n", "MIERU"), 0)
            with self.assertRaises(ValueError):
                run.direct_report(b"AVARI_DIRECT HY2\n", "MIERU")

    def test_mieru_cluster_selection(self):
        for args in ([], ["--cluster", "bin", "--combined"]):
            result = subprocess.run([sys.executable, "-B", run.__file__, "missing",
                                     "--sha512", "a"*128, "--runtime", "rt",
                                     "--mieru-cluster", *args], capture_output=True)
            self.assertEqual(result.returncode, 2)
            self.assertIn(b"--mieru-cluster requires", result.stderr)
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(run.direct_report(b"AVARI_DIRECT MIERU_CLUSTER\n", "MIERU_CLUSTER"), 0)
            for marker in (b"MIERU", b"COMBINED", b"CLUSTER"):
                with self.assertRaises(ValueError):
                    run.direct_report(b"AVARI_DIRECT " + marker, "MIERU_CLUSTER")

    def test_vless_cluster_selection(self):
        for args in ([], ["--cluster", "bin", "--mieru-cluster"], ["--cluster", "bin", "--combined"]):
            result = subprocess.run([sys.executable, "-B", run.__file__, "missing",
                                     "--sha512", "a"*128, "--runtime", "rt",
                                     "--vless-cluster", "xray", *args], capture_output=True)
            self.assertEqual(result.returncode, 2)
            self.assertIn(b"--vless-cluster requires", result.stderr)
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(run.direct_report(b"AVARI_DIRECT VLESS_CLUSTER\n", "VLESS_CLUSTER"), 0)
            for marker in (b"VLESS", b"COMBINED", b"CLUSTER"):
                with self.assertRaises(ValueError):
                    run.direct_report(b"AVARI_DIRECT " + marker, "VLESS_CLUSTER")

    def test_serial(self):
        text = b"".join(f"AVARI_LAB {k} OK\r\n".encode() for k in run.CHECKS)
        end = b"AVARI_LAB END\r\n"
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(run.report(text + end), 0)
            self.assertEqual(run.report(text.replace(b"OK", b"UNAVAILABLE", 1) + end), 2)
        for malformed in (text, end, text + text + end, end + text, text + end + end):
            with self.assertRaises(ValueError):
                run.report(malformed)

    def test_timeout_cleanup(self):
        with patch.object(sys, "argv", ["run.py", "image", "--sha512", "a"*128]), \
                patch.object(run, "run", side_effect=subprocess.TimeoutExpired("qemu", 1)) as mock, \
                patch.object(run.signal, "signal"), contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(run.main(), 1)
            self.assertFalse(mock.call_args.args[1].exists())


if __name__ == "__main__":
    unittest.main()
