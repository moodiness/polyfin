"""Replay macOS queue failures without a GitHub token or network access."""

import os
import unittest
from pathlib import Path
from unittest.mock import patch

import ci_macos_retry as policy


REPO = "example/polyfin"
APPLE = "Server, Desktop and package on macOS on Apple silicon"
INTEL = "Polyfin Desktop and package on macOS on Intel"


class RetryTest(unittest.TestCase):
    def setUp(self):
        self.run_info = dict(id=45, run_attempt=1, name="CI", path=".github/workflows/ci.yml",
                             head_repository={"full_name": REPO}, head_sha="a" * 40,
                             head_branch="v0.169.0", event="push", status="completed", conclusion="failure")
        base = dict(run_id=45, run_attempt=1, head_sha="a" * 40, status="completed")
        self.mac = dict(base, id=22, name=APPLE, labels=["macos-15"], conclusion="cancelled",
                        runner_id=0, runner_name="", steps=[],
                        check_run_url=f"https://api.github.com/repos/{REPO}/check-runs/22")
        self.other = dict(base, id=21, name="Build the image", conclusion="success")
        self.page = dict(total_count=3, jobs=[self.other, self.mac, dict(base, id=23, conclusion="skipped")])
        self.failure = dict(path=".github", annotation_level="failure",
                            message="The job was not acquired by Runner of type hosted even after multiple attempts")
        self.annotations = [self.failure, dict(annotation_level="notice", message="Queue delay")]
        self.ref = "refs/tags/v0.169.0"
        self.sha = self.run_info["head_sha"]
        self.current = self.run_info.copy()
        self.posts = []

    def api(self, path, method="GET"):
        if method == "POST":
            self.posts.append(path)
            return
        return {
            f"actions/runs/45/attempts/{self.run_info['run_attempt']}/jobs?per_page=100": self.page,
            "check-runs/22/annotations?per_page=100": self.annotations,
            f"commits/{self.ref}": {"sha": self.sha},
            "actions/runs/45": self.current,
        }[path]

    def check(self, allowed=False):
        self.posts.clear()
        result = policy.retry(self.run_info, REPO, self.api)
        self.assertEqual(self.posts, ["actions/jobs/22/rerun"] if allowed else [], result)

    def test_both_macs_match_the_jobs_in_ci(self):
        ci = (Path(__file__).resolve().parents[1] / ".github/workflows/ci.yml").read_text()
        for name, label in ((APPLE, "macos-15"), (INTEL, "macos-15-intel")):
            job = ci.split("    name: " + name + "\n")[1].split("    steps:")[0]
            self.assertIn(f"    runs-on: {label}\n", job)
            self.mac.update(name=name, labels=[label])
            self.check(allowed=True)

    def test_main_and_prerelease(self):
        for event, ref in (("schedule", "heads/main"), ("push", "heads/main"),
                           ("workflow_dispatch", "heads/main"), ("push", "tags/v1.2.3-rc.2")):
            self.run_info.update(event=event, head_branch=ref.split("/")[1])
            self.current = self.run_info.copy()
            self.ref = "refs/" + ref
            self.check(allowed=True)

    def test_attempt_limit_includes_manual_reruns(self):
        for attempt in range(1, 8):
            self.run_info["run_attempt"] = self.current["run_attempt"] = attempt
            for job in self.page["jobs"]:
                job["run_attempt"] = attempt
            self.check(allowed=attempt <= 5)

    def test_wrong_workflow_forks_prs_and_manual_cancellation_do_not_read_jobs(self):
        for change in (dict(path=".github/workflows/other.yml"), dict(head_branch="feature"),
                       dict(head_repository={"full_name": "fork/polyfin"}), dict(event="pull_request"),
                       dict(event="workflow_dispatch"), dict(status="in_progress"),
                       dict(conclusion="cancelled"), dict(conclusion="success")):
            with self.subTest(change=change):
                policy.retry(self.run_info | change, REPO, lambda *args, **kwargs: self.fail("API call"))

    def test_never_retry_a_job_that_started_or_failed(self):
        for change in (dict(name="Other"), dict(labels=["self-hosted"]), dict(runner_name="Mac"),
                       dict(runner_id=71), dict(steps=[{"name": "Set up job"}]), dict(steps=None),
                       dict(conclusion="failure"), dict(conclusion="timed_out"), dict(check_run_url=""),
                       dict(run_id=44), dict(run_attempt=2), dict(head_sha="b" * 40)):
            with self.subTest(change=change), patch.dict(self.mac, change):
                self.check()

    def test_partial_or_mixed_results(self):
        for change in (dict(conclusion="failure"), dict(conclusion="cancelled"),
                       dict(status="queued"), dict(conclusion="timed_out")):
            with self.subTest(change=change), patch.dict(self.other, change):
                self.check()
        self.page["total_count"] += 1
        self.check()

    def test_two_unassigned_macs_need_review(self):
        self.page["jobs"][2] = self.mac | dict(id=23, name=INTEL, labels=["macos-15-intel"])
        self.check()

    def test_require_the_specific_failure_annotation(self):
        for change in (dict(message="The operation was canceled."), dict(annotation_level="notice"),
                       dict(message="Runner failed to start"), dict(path="file.go")):
            with self.subTest(change=change), patch.dict(self.failure, change):
                self.check()
        self.annotations.append(dict(annotation_level="failure", message="Other error"))
        self.check()
        self.annotations.clear()
        self.check()

    def test_full_annotation_page_might_hide_another_failure(self):
        self.annotations.extend([{"annotation_level": "notice"}] * 98)
        self.check()

    def test_stale_event_or_moved_ref(self):
        for change in (dict(run_attempt=2), dict(status="in_progress"), dict(conclusion="success"),
                       dict(head_sha="b" * 40), dict(head_branch="main"), dict(id=46)):
            with self.subTest(change=change), patch.dict(self.current, change):
                self.check()
        self.sha = "b" * 40
        self.check()

    @patch.dict(os.environ, GITHUB_REPOSITORY=REPO, GH_TOKEN="test-only")
    @patch("http.client.HTTPSConnection")
    def test_uncertain_write_is_never_repeated_or_redirected(self, connect):
        connection = connect.return_value
        path = "actions/jobs/22/rerun"
        for status in (302, 403, 502, None):
            with self.subTest(status=status):
                connection.reset_mock()
                connection.getresponse.side_effect = TimeoutError if status is None else None
                connection.getresponse.return_value.status = status
                with self.assertRaises((RuntimeError, TimeoutError)):
                    policy.github(path, method="POST")
                connection.request.assert_called_once()
                self.assertEqual(connection.request.call_args.args, ("POST", f"/repos/{REPO}/{path}"))
                connection.close.assert_called_once()


if __name__ == "__main__":
    unittest.main()
