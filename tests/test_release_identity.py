import pathlib
import subprocess
import unittest


SCRIPT = pathlib.Path(__file__).resolve().parents[1] / "scripts" / "check_release_identity.sh"


class ReleaseIdentity(unittest.TestCase):
    def test_tag_at_dispatch_commit_is_allowed(self):
        sha = "a" * 40
        result = subprocess.run(["bash", str(SCRIPT), sha, sha], capture_output=True)
        self.assertEqual(result.returncode, 0, result.stderr.decode())

    def test_older_tag_is_rejected(self):
        result = subprocess.run(["bash", str(SCRIPT), "a" * 40, "b" * 40], capture_output=True)
        self.assertNotEqual(result.returncode, 0)


if __name__ == "__main__":
    unittest.main()
