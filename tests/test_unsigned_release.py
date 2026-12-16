import os
from pathlib import Path
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[1]
TAG = "v0.1.0-rc1"
SHA = "a" * 40


def publisher_script():
    # Execute the actual block from the GitLab configuration without requiring
    # a YAML dependency in the repository's standard-library test suite.
    job = (ROOT / ".gitlab/ci/release.yml").read_text().split("release_publish:\n", 1)[1]
    block = job.split("  script:\n    - |\n", 1)[1]
    lines = []
    for line in block.splitlines():
        if line and not line.startswith("      "):
            break
        lines.append(line[6:])
    return "\n".join(lines) + "\n"


class UnsignedReleaseApproval(unittest.TestCase):
    def run_publisher(self, approval, tag=TAG, sha=SHA):
        with tempfile.TemporaryDirectory() as directory:
            tmp = Path(directory)
            marker = tmp / "published"
            glab = tmp / "glab"
            glab.write_text('#!/bin/sh\nprintf "%s\\n" "$*" > "$PUBLISH_MARKER"\n')
            glab.chmod(0o755)
            env = {**os.environ, "PATH": str(tmp) + os.pathsep + os.environ.get("PATH", ""),
                   "CI_COMMIT_TAG": tag, "CI_COMMIT_SHA": sha,
                   "ALLOW_UNSIGNED_RELEASE": approval, "PUBLISH_MARKER": str(marker)}
            proc = subprocess.run(["sh", "-c", publisher_script()], cwd=tmp, env=env,
                                  capture_output=True, text=True, check=False)
            return proc, marker.read_text() if marker.exists() else None

    def test_only_exact_tag_and_commit_authorize_publication(self):
        proc, published = self.run_publisher(f"{TAG}@{SHA}")
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertIn(TAG, published)
        self.assertIn(SHA, published)

        for approval, tag, sha in (("true", TAG, SHA), ("", TAG, SHA),
                                    (f"{TAG}@{SHA}", "v0.1.0-rc2", SHA),
                                    (f"{TAG}@{SHA}", TAG, "b" * 40),
                                    ("@", "", "")):
            with self.subTest(approval=approval, tag=tag, sha=sha):
                proc, published = self.run_publisher(approval, tag, sha)
                self.assertNotEqual(proc.returncode, 0)
                self.assertIsNone(published)


if __name__ == "__main__":
    unittest.main()
