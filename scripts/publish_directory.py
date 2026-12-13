"""Publish only the service data. The GitHub contents API signs the bot commit."""
import base64
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess

REPO = "byShadow64/volna"
BRANCH = "catalog-v1"
TARGET = "catalog/verified.tsv"
MARK = f"Volna {REPO} directory v1 SHA256 "


def github(path, body=None):
    cmd = ["gh", "api", f"repos/{REPO}/{path}"]
    if body is not None:
        cmd.extend(["-X", "PUT" if path.startswith("contents/") else "POST", "--input", "-"])
    return json.loads(subprocess.check_output(cmd, input=json.dumps(body).encode() if body else None))


def revision(data):
    if not (0 < len(data) <= 12288) or not data.endswith(b"\n") or b"\r" in data:
        raise ValueError("Expected bounded UTF-8 TSV with LF endings")
    header, *rows = data.decode("utf-8").splitlines()
    if not re.fullmatch(r"volna-directory-v1\t[1-9][0-9]{0,8}", header) or not 1 <= len(rows) <= 64:
        raise ValueError("Invalid directory version or size")
    seen = set()
    for row in rows:
        name, host, aliases = row.split("\t")
        if not (name.strip() == name and name and aliases and host not in seen and len(host) <= 253 and
                re.fullmatch(r"(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}", host)):
            raise ValueError("Unexpected directory entry")
        seen.add(host)
    return int(header.split("\t")[1])


def main():
    if os.environ.get("GITHUB_REPOSITORY") != REPO or os.environ.get("GITHUB_REF") != "refs/heads/main":
        raise RuntimeError("Run via the repository workflow on main")
    data = Path("catalog/services.tsv").read_bytes()
    version = revision(data)
    head = github("git/ref/heads/main")["object"]["sha"]
    if head != os.environ["GITHUB_SHA"]:
        raise RuntimeError("A newer main revision is available")
    if not any(r["ref"] == "refs/heads/" + BRANCH for r in github("git/matching-refs/heads/" + BRANCH)):
        github("git/refs", {"ref": "refs/heads/" + BRANCH, "sha": head})
    files = github(f"contents/catalog?ref={BRANCH}")
    message = MARK + hashlib.sha256(data).hexdigest()
    body = {"branch": BRANCH, "message": message, "content": base64.b64encode(data).decode()}
    for f in files:
        if f["path"] == TARGET:
            old = base64.b64decode(github(f"contents/{TARGET}?ref={BRANCH}")["content"])
            if old != data and revision(old) >= version:
                raise ValueError("Increase the directory version before publishing changes")
            if old == data:
                print("Identical directory already published")
                return
            body["sha"] = f["sha"]
    published = github("contents/" + TARGET, body)
    commit = github("commits/" + published["commit"]["sha"])
    proof = commit["commit"]["verification"]
    if (commit["author"]["id"] != 41898282 or not proof["verified"] or proof["reason"] != "valid"
            or commit["commit"]["message"] != message):
        raise RuntimeError("Unverified publication")
    print("Verified catalog", version, commit["sha"])


if __name__ == "__main__":
    main()
