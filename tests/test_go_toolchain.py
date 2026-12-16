import os
from pathlib import Path
import subprocess
import tempfile
import unittest


SCRIPT = Path(__file__).resolve().parents[1] / "scripts" / "check_go_toolchain.sh"


class GoToolchain(unittest.TestCase):
    def check_version(self, expected, actual):
        with tempfile.TemporaryDirectory() as directory:
            tmp = Path(directory)
            (tmp / ".go-version").write_text(expected)
            fake_go = tmp / "go"
            fake_go.write_text('#!/bin/sh\nprintf "%s\\n" "$FAKE_GO_VERSION"\n')
            fake_go.chmod(0o755)
            env = {**os.environ, "PATH": str(tmp) + os.pathsep + os.environ.get("PATH", ""),
                   "FAKE_GO_VERSION": actual}
            return subprocess.run(["bash", str(SCRIPT)], cwd=tmp, env=env,
                                  capture_output=True, text=True, check=False)

    def test_matching_patch_is_accepted(self):
        self.assertEqual(self.check_version("1.26.12\n", "go1.26.12").returncode, 0)

    def test_different_patch_and_range_are_rejected(self):
        self.assertNotEqual(self.check_version("1.26.12\n", "go1.26.11").returncode, 0)
        self.assertNotEqual(self.check_version("1.26\n", "go1.26.12").returncode, 0)


if __name__ == "__main__":
    unittest.main()
