#!/usr/bin/env python3
"""Fail closed unless a protected tag passed the canonical GitLab checks."""

import json
import re
import sys
import urllib.parse
import urllib.request

API = "https://gitlab.qking.dev/api/v4/projects/6"
TAG = re.compile(r"v[0-9]+\.[0-9]+\.[0-9]+-[0-9A-Za-z.-]+\Z")
SHA = re.compile(r"[0-9a-f]{40}\Z")
REQUIRED = frozenset({
    "go-test", "repository-tests", "golangci-lint", "gitleaks",
    "govulncheck", "trivy", "release_build",
})


def verify(tag, sha, tag_info, branch, pipeline, jobs):
    if not TAG.fullmatch(tag) or not SHA.fullmatch(sha):
        raise ValueError("invalid tag or commit SHA")
    if tag_info.get("protected") is not True or tag_info.get("commit", {}).get("id") != sha:
        raise ValueError("GitLab tag is unprotected or points to a different commit")
    # Require the exact current protected default branch tip, independently
    # of any ancestry assertion made by the candidate tag's own CI policy.
    if (branch.get("name") != "main" or branch.get("default") is not True
            or branch.get("protected") is not True
            or branch.get("commit", {}).get("id") != sha):
        raise ValueError("GitLab tag does not match the protected default branch tip")
    if (pipeline.get("ref") != tag or pipeline.get("sha") != sha
            or pipeline.get("source") != "push" or pipeline.get("tag") is not True
            or pipeline.get("status") not in {"success", "failed"}):
        raise ValueError("GitLab pipeline is not a completed pipeline for the tag")
    by_name = {}
    for job in jobs:
        name = job.get("name")
        if name in by_name:
            raise ValueError("ambiguous duplicate job names")
        by_name[name] = job.get("status")
        # Only the explicitly nonblocking evaluation and the intentionally
        # gated publisher may fail. New failed jobs must not be ignored.
        if (job.get("status") != "success"
                and name not in {"semgrep-evaluation", "release_publish"}):
            raise ValueError(f"GitLab job {name} did not pass")
    missing = sorted(name for name in REQUIRED if by_name.get(name) != "success")
    if missing:
        raise ValueError("required GitLab checks did not pass: " + ", ".join(missing))
    # Unsigned GitLab publication intentionally fails unless explicitly enabled.
    # Its failure cannot stand in for success of any of the required checks.
    if by_name.get("release_publish") not in {"success", "failed"}:
        raise ValueError("GitLab release job has not finished")


def get(path):
    request = urllib.request.Request(API + path, headers={"Accept": "application/json"})
    with urllib.request.urlopen(request, timeout=20) as response:
        return json.load(response)


def main():
    if len(sys.argv) != 3:
        raise ValueError("usage: check_gitlab_release.py TAG SHA")
    tag, sha = sys.argv[1:]
    if not TAG.fullmatch(tag) or not SHA.fullmatch(sha):
        raise ValueError("invalid tag or commit SHA")
    encoded = urllib.parse.quote(tag, safe="")
    tag_info = get("/repository/tags/" + encoded)
    branch = get("/repository/branches/main")
    query = urllib.parse.urlencode({"ref": tag, "sha": sha, "source": "push", "per_page": 100})
    pipelines = get("/pipelines?" + query)
    if not pipelines:
        raise ValueError("no GitLab pipeline for this tag and commit")
    # The API returns newest first. Do not fall back to an older successful run.
    pipeline_id = pipelines[0]["id"]
    pipeline = get(f"/pipelines/{pipeline_id}")
    jobs = get(f"/pipelines/{pipeline_id}/jobs?per_page=100")
    if len(jobs) >= 100:
        raise ValueError("too many jobs to verify without pagination")
    verify(tag, sha, tag_info, branch, pipeline, jobs)
    print(f"Verified GitLab pipeline {pipeline_id} for {tag} ({sha}).")


if __name__ == "__main__":
    try:
        main()
    except (ValueError, KeyError, TypeError, OSError) as exc:
        print(f"GitLab release gate failed: {exc}", file=sys.stderr)
        sys.exit(1)
