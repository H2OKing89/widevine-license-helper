import importlib.util
from pathlib import Path
import unittest

SPEC = importlib.util.spec_from_file_location(
    "check_gitlab_release", Path(__file__).resolve().parents[1] / "scripts/check_gitlab_release.py"
)
gate = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(gate)


class ReleaseGate(unittest.TestCase):
    def setUp(self):
        self.tag = "v0.1.0-rc1"
        self.sha = "a" * 40
        self.tag_info = {"protected": True, "commit": {"id": self.sha}}
        self.branch = {
            "name": "main", "default": True, "protected": True,
            "commit": {"id": self.sha},
        }
        self.pipeline = {
            "ref": self.tag, "sha": self.sha, "source": "push", "tag": True,
            "status": "success",
        }
        self.jobs = [{"name": name, "status": "success"} for name in gate.REQUIRED]
        self.jobs.append({"name": "semgrep-evaluation", "status": "failed"})

    def check(self):
        gate.verify(self.tag, self.sha, self.tag_info, self.branch, self.pipeline, self.jobs)

    def test_verified_checks_allow_signed_publication(self):
        self.check()

    def test_each_required_check_is_mandatory(self):
        for job in self.jobs:
            if job["name"] in gate.REQUIRED:
                with self.subTest(job=job["name"]):
                    job["status"] = "failed"
                    with self.assertRaises(ValueError):
                        self.check()
                    job["status"] = "success"

    def test_missing_or_ambiguous_job_fails(self):
        self.jobs.pop(0)
        with self.assertRaises(ValueError):
            self.check()
        self.setUp()
        self.jobs.append(dict(self.jobs[0]))
        with self.assertRaises(ValueError):
            self.check()

    def test_new_blocking_failure_is_not_ignored(self):
        self.jobs.append({"name": "additional-security-check", "status": "failed"})
        with self.assertRaises(ValueError):
            self.check()

    def test_unprotected_or_mismatched_tag_fails(self):
        self.tag_info["protected"] = False
        with self.assertRaises(ValueError):
            self.check()
        self.setUp()
        self.tag_info["commit"]["id"] = "b" * 40
        with self.assertRaises(ValueError):
            self.check()

    def test_tag_must_match_protected_default_branch_tip(self):
        for key, bad in (("name", "other"), ("default", False), ("protected", False)):
            with self.subTest(key=key):
                original = self.branch[key]
                self.branch[key] = bad
                with self.assertRaises(ValueError):
                    self.check()
                self.branch[key] = original
        # A previously reviewed release commit is insufficient once main has
        # advanced: the tag must still match the authoritative policy tip.
        self.branch["commit"]["id"] = "b" * 40
        with self.assertRaises(ValueError):
            self.check()

    def test_pipeline_must_be_completed_for_exact_tag_and_commit(self):
        for key, bad in (("ref", "v0.1.0-rc2"), ("sha", "b" * 40),
                         ("source", "schedule"), ("tag", False), ("status", "running")):
            with self.subTest(key=key):
                original = self.pipeline[key]
                self.pipeline[key] = bad
                with self.assertRaises(ValueError):
                    self.check()
                self.pipeline[key] = original

        self.pipeline["status"] = "failed"
        with self.assertRaises(ValueError):
            self.check()

    def test_unfinished_publication_and_stable_tags_fail(self):
        next(job for job in self.jobs if job["name"] == "release_publish")["status"] = "running"
        with self.assertRaises(ValueError):
            self.check()
        self.setUp()
        self.tag = "v0.1.0"
        with self.assertRaises(ValueError):
            self.check()


if __name__ == "__main__":
    unittest.main()
