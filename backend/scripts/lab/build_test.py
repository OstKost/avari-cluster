"""Offline negative checks for the image preparation helper."""
import contextlib
import io
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import build


class BuildTests(unittest.TestCase):
    def test_metadata_mismatch(self):
        with tempfile.TemporaryDirectory() as tmp:
            seed = Path(tmp)
            (seed / "bad").write_bytes(b"unexpected metadata")
            with patch.object(subprocess, "run"), self.assertRaisesRegex(ValueError, "metadata"):
                build.download(seed, "bad", "0" * 64)

    def test_bad_image_or_existing_output(self):
        with tempfile.TemporaryDirectory() as tmp:
            image = Path(tmp) / "base"
            image.write_bytes(b"synthetic")
            for dest, code in ((image, 2), (Path(tmp) / "new", 1)):
                result = subprocess.run([sys.executable, "-B", build.__file__, image,
                                         "--sha512", "0" * 128, "--output", dest],
                                        capture_output=True)
                self.assertEqual(result.returncode, code)
                self.assertEqual(image.read_bytes(), b"synthetic")
                self.assertEqual(list(Path(tmp).iterdir()), [image])

    def test_failed_probe_does_not_save_copy(self):
        def fake_prepare(work, image, expected):
            (work / "disk.qcow2").write_bytes(b"synthetic")
        with tempfile.TemporaryDirectory() as tmp:
            dest = Path(tmp) / "out"
            result = subprocess.CompletedProcess([], 2, "nftables UNAVAILABLE", "")
            with patch.object(sys, "argv", ["build", "base", "--sha512", "a" * 128,
                                            "--output", str(dest)]), \
                    patch.object(build, "prepare", fake_prepare), \
                    patch.object(build.signal, "signal"), \
                    patch.object(subprocess, "run", return_value=result), \
                    contextlib.redirect_stderr(io.StringIO()), contextlib.redirect_stdout(io.StringIO()):
                self.assertEqual(build.main(), 1)
            self.assertEqual(list(Path(tmp).iterdir()), [])


if __name__ == "__main__":
    unittest.main()
