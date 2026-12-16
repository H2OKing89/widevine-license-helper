import base64
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
SCRIPT = ROOT / "scripts/sign_release.sh"


class ReleaseSigning(unittest.TestCase):
    def test_signed_checksums_and_metadata_detect_tampering(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            dist = root / "dist"
            dist.mkdir()
            private = root / "private.pem"
            public = root / "release-signing-public.pub"
            subprocess.run(["openssl", "genpkey", "-algorithm", "EC", "-pkeyopt",
                            "ec_paramgen_curve:P-256", "-out", str(private)], check=True, capture_output=True)
            subprocess.run(["openssl", "pkey", "-in", str(private), "-pubout", "-out", str(public)],
                           check=True, capture_output=True)
            (root / ".go-version").write_text("1.26.12\n")
            (dist / "binary").write_bytes(b"synthetic binary")
            checksums = subprocess.check_output(["sha256sum", "binary"], cwd=dist)
            (dist / "SHA256SUMS").write_bytes(checksums)
            env = {**os.environ, "RELEASE_SIGNING_KEY_B64": base64.b64encode(private.read_bytes()).decode(),
                   "CI_COMMIT_TAG": "v0.1.0-alpha.1", "CI_COMMIT_SHA": "a" * 40,
                   "CI_PIPELINE_URL": "https://example.test/pipeline/1"}
            subprocess.run(["sh", str(SCRIPT)], cwd=root, env=env, check=True, capture_output=True)
            self.assertIn("commit=" + "a" * 40, (dist / "BUILDINFO.txt").read_text())
            subprocess.run(["openssl", "dgst", "-sha256", "-verify", str(public), "-signature",
                            str(dist / "SHA256SUMS.sig"), str(dist / "SHA256SUMS")], check=True, capture_output=True)
            (dist / "SHA256SUMS").write_bytes((dist / "SHA256SUMS").read_bytes() + b"tampered")
            self.assertNotEqual(subprocess.run(["openssl", "dgst", "-sha256", "-verify", str(public),
                                                "-signature", str(dist / "SHA256SUMS.sig"),
                                                str(dist / "SHA256SUMS")], capture_output=True).returncode, 0)

    def test_missing_key_fails_closed(self):
        with tempfile.TemporaryDirectory() as directory:
            env = {k: v for k, v in os.environ.items() if k != "RELEASE_SIGNING_KEY_B64"}
            self.assertNotEqual(subprocess.run(["sh", str(SCRIPT)], cwd=directory, env=env,
                                                capture_output=True).returncode, 0)


if __name__ == "__main__":
    unittest.main()
