"""Handle one completed CI attempt. Run only from the default branch."""

import http.client
import json
import os
import re
from pathlib import Path


MACS = {
    "Server, Desktop and package on macOS on Apple silicon": "macos-15",
    "Polyfin Desktop and package on macOS on Intel": "macos-15-intel",
}
NO_RUNNER = "The job was not acquired by Runner of type hosted even after multiple attempts"
MAX_RETRIES = 5


def ci_ref(run, repo):
    if (
        run["path"] != ".github/workflows/ci.yml"
        or run["name"] != "CI"
        or run["head_repository"]["full_name"] != repo
        or run["status"] != "completed"
        or run["conclusion"] != "failure"
    ):
        return None
    branch = run["head_branch"]
    if branch == "main" and run["event"] in ("push", "schedule", "workflow_dispatch"):
        return "refs/heads/main"
    if run["event"] == "push" and re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?", branch):
        return "refs/tags/" + branch
    return None


def unassigned_mac(run, page):
    # Inspect the entire attempt. Never hide a second failure, including one
    # outside the Mac jobs. CI fits on one page. Stop if that ever changes.
    jobs = page["jobs"]
    if len(jobs) != page["total_count"]:
        return None
    candidate = None
    for job in jobs:
        if (
            job["run_id"] != run["id"]
            or job["run_attempt"] != run["run_attempt"]
            or job["head_sha"] != run["head_sha"]
            or job["status"] != "completed"
        ):
            return None
        if job["conclusion"] in ("success", "skipped"):
            continue
        # GitHub sets started_at even when a job never left the queue.
        if (
            candidate is not None
            or job["conclusion"] != "cancelled"
            or job["name"] not in MACS
            or job["labels"] != [MACS[job["name"]]]
            or job["steps"] != []
            or job["runner_id"] != 0
            or job["runner_name"] != ""
        ):
            return None
        candidate = job
    return candidate


def retry(run, repo, api):
    ref = ci_ref(run, repo)
    if not ref:
        return "No retry. This is not a failed main or release build."
    attempt = run["run_attempt"]
    # Attempt 1 is the original run. Manual reruns count toward the same cap.
    if not 1 <= attempt <= MAX_RETRIES:
        return "Automatic retry limit reached. Check the latest attempt before rerunning a job."

    path = f"actions/runs/{run['id']}"
    job = unassigned_mac(run, api(f"{path}/attempts/{attempt}/jobs?per_page=100"))
    if not job:
        return "No retry. Expected one unassigned Mac and no other failures."

    # A cancellation or a queue delay notice alone is not evidence that
    # GitHub ran out of machines. Check the failure on this job only.
    check = f"check-runs/{job['id']}"
    if job["check_run_url"] != f"https://api.github.com/repos/{repo}/{check}":
        return "No retry. The job and check do not match."
    annotations = api(f"{check}/annotations?per_page=100")
    failures = [a for a in annotations if a["annotation_level"] == "failure"]
    if (
        len(annotations) >= 100
        or len(failures) != 1
        or failures[0]["path"] != ".github"
        or failures[0]["message"] != NO_RUNNER
    ):
        return "No retry. GitHub did not confirm a runner allocation failure."

    # A new push or a manual rerun may have overtaken the completion event.
    if api(f"commits/{ref}")["sha"] != run["head_sha"]:
        return "No retry. The ref has moved."
    current = api(path)
    if (
        ci_ref(current, repo) != ref
        or current["id"] != run["id"]
        or current["head_sha"] != run["head_sha"]
        or current["run_attempt"] != attempt
    ):
        return "No retry. The run has changed."

    api(f"actions/jobs/{job['id']}/rerun", method="POST")
    return f"Requested retry {attempt} of {MAX_RETRIES} for {job['name']}."


def github(path, method="GET"):
    # Use only the repository API. Do not follow redirects or repeat a POST
    # whose outcome is unknown.
    connection = http.client.HTTPSConnection("api.github.com", timeout=15)
    try:
        connection.request(method, f"/repos/{os.environ['GITHUB_REPOSITORY']}/{path}", headers={
            "Authorization": "Bearer " + os.environ["GH_TOKEN"],
            "User-Agent": "polyfin-ci",
            "Accept": "application/vnd.github+json",
            "X-GitHub-Api-Version": "2022-11-28",
        })
        response = connection.getresponse()
        if response.status != (201 if method == "POST" else 200):
            raise RuntimeError(f"GitHub returned HTTP {response.status} for {method} {path}")
        if method == "GET":
            return json.load(response)
    finally:
        connection.close()


if __name__ == "__main__":
    event = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_text())
    run = event["workflow_run"]
    repo = os.environ["GITHUB_REPOSITORY"]
    message = retry(run, repo, github)
    print(message)
    with open(os.environ["GITHUB_STEP_SUMMARY"], "a") as summary:
        print(f"[CI run](https://github.com/{repo}/actions/runs/{run['id']}) "
              f"(attempt {run['run_attempt']}). {message}", file=summary)
