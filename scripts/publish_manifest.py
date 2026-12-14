"""Publish a release checksum file once, with a GitHub-signed bot commit."""
import base64
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import time

REPO = "byShadow64/volna"
BRANCH = "release-manifests-v1"
REF = "refs/heads/" + BRANCH
# Reject a change in GitHub's signing format before shipping an update that
# the desktop verifier (GitHubSignature.cs) would not be able to install.
COMMIT_FORM = (r"tree [0-9a-f]{40}\nparent [0-9a-f]{40}\n"
               r"author github-actions\[bot\] <41898282\+github-actions\[bot\]@users\.noreply\.github\.com> [0-9]{10} \+0000\n"
               r"committer GitHub <noreply@github\.com> [0-9]{10} \+0000\n\n")


def github(path, body=None):
    cmd = ["gh", "api", "--hostname", "github.com", f"repos/{REPO}/{path}"]
    if body is not None:
        cmd.extend(["-X", "PUT" if path.startswith("contents/") else "POST", "--input", "-"])
    return json.loads(subprocess.check_output(cmd, input=json.dumps(body).encode() if body else None, timeout=45))


def inputs():
    tag = os.environ.get("GITHUB_REF_NAME", "")
    head = os.environ.get("GITHUB_SHA", "")
    if (os.environ.get("GITHUB_REPOSITORY") != REPO or os.environ.get("GITHUB_REF") != "refs/tags/" + tag
            or not re.fullmatch(r"v[1-9][0-9]{0,4}(?:\.(?:0|[1-9][0-9]{0,4})){2}", tag)
            or any(int(n) >= 65535 for n in tag[1:].split(".")) or not re.fullmatch("[0-9a-f]{40}", head)):
        raise RuntimeError("Expected an official release tag and commit")
    data = Path("dist/SHA256SUMS.txt").read_bytes()
    digest = hashlib.sha256(data).hexdigest()
    files = (f"Volna-{tag[1:]}-windows-amd64.zip", "Volna.exe", "app/Volna.Core.exe")
    pattern = "".join("[0-9a-f]{64}  " + re.escape(name) + "\n" for name in files)
    if os.environ.get("MANIFEST") != digest or not re.fullmatch(pattern.encode(), data):
        raise ValueError("Manifest differs from the tested build or release version")
    return tag, head, data, f"Volna {REPO} update {tag} SHA256 {digest}"


def main(history_path=None):
    tag, head, data, message = inputs()
    if github("commits/" + tag)["sha"] != head:
        raise RuntimeError("The tag no longer points to the tested commit")
    if not any(r["ref"] == REF for r in github("git/matching-refs/heads/" + BRANCH)):
        github("git/refs", {"ref": REF, "sha": head})

    path = f"manifests/{tag}.txt"
    history = f"commits?sha={BRANCH}&path={path}&per_page=1"
    latest = github(history)
    published = None
    if latest == []:
        # Never pass a blob SHA. Even a concurrent publication cannot be overwritten.
        result = github("contents/" + path, {"branch": BRANCH, "message": message,
                                             "content": base64.b64encode(data).decode()})
        published = result["commit"]["sha"]
        # The commits endpoint may lag behind the contents API for a few seconds.
        for delay in (0, 1, 2, 4, 8):
            time.sleep(delay)
            latest = github(history)
            if latest != []:
                break
    if not isinstance(latest, list) or len(latest) != 1:
        raise RuntimeError("Expected one latest manifest commit")
    commit = latest[0]
    proof = commit["commit"]["verification"]
    author = commit["author"] or {}
    if (not re.fullmatch("[0-9a-f]{40}", commit["sha"])
            or (published is not None and commit["sha"] != published)
            or author.get("id") != 41898282 or author.get("login") != "github-actions[bot]"
            or author.get("type") != "Bot" or proof["verified"] is not True or proof["reason"] != "valid"
            or commit["commit"]["message"] != message
            or not re.fullmatch(COMMIT_FORM + re.escape(message), proof.get("payload") or "")
            or not (proof.get("signature") or "").startswith("-----BEGIN PGP SIGNATURE-----\n\n")
            or not proof["signature"].rstrip("\n").endswith("\n-----END PGP SIGNATURE-----")):
        raise RuntimeError("Unverified manifest publication")
    remote = github(f"contents/{path}?ref={BRANCH}")
    if (remote["type"] != "file" or remote["path"] != path or remote["encoding"] != "base64"
            or base64.b64decode(remote["content"].replace("\n", ""), validate=True) != data):
        raise RuntimeError("Published manifest differs from the tested build")
    # Pass this exact response to the pinned desktop verifier in the next
    # step. It needs neither a token nor another request to GitHub.
    if history_path is not None:
        with history_path.open("x", encoding="utf-8") as output:
            json.dump(latest, output, separators=(",", ":"))
    print("Verified update manifest", tag, commit["sha"])


if __name__ == "__main__":
    main(Path(os.environ["RUNNER_TEMP"]) / "volna-update-history.json")
