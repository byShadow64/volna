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
DESKTOP = Path(__file__).resolve().parents[1] / "desktop" / "SurveyCatalog.cs"
RESERVED = {"arpa", "example", "exe", "home", "internal", "invalid", "lan", "local",
            "localhost", "onion", "test"}


def github(path, body=None):
    cmd = ["gh", "api", f"repos/{REPO}/{path}"]
    if body is not None:
        cmd.extend(["-X", "PUT" if path.startswith("contents/") else "POST", "--input", "-"])
    return json.loads(subprocess.check_output(cmd, input=json.dumps(body).encode() if body else None))


def built_in_services():
    # Keep search aliases and domain ownership unambiguous in SurveyCatalog.
    # TestDesktopDomainOwnership also cross-checks these cards with the core.
    source = DESKTOP.read_text("utf-8")
    cards = re.findall(r'new SurveyService\("([^"]+)", "([^"]+)", "[^"]+", "([^"]+)",\s*"([^"]+)"\)', source)
    if not cards or len(cards) != source.count("new SurveyService("):
        raise ValueError("Cannot verify built-in service ownership")
    names, domains = set(), set()
    for service, name, aliases, hosts in cards:
        names.update(s.casefold() for s in (service, name, *aliases.split("|")))
        domains.update(hosts.split(","))
    return names, domains


def revision(data, *, existing=False):
    if not (0 < len(data) <= 12288) or not data.endswith(b"\n") or b"\r" in data:
        raise ValueError("Expected bounded UTF-8 TSV with LF endings")
    header, *rows = data[:-1].decode("utf-8").split("\n")
    if not re.fullmatch(r"volna-directory-v1\t[1-9][0-9]{0,8}", header) or not 1 <= len(rows) <= 64:
        raise ValueError("Invalid directory version or size")
    version = int(header.split("\t")[1])
    if existing:
        # A previous directory entry may now be a built-in service.
        return version
    names, domains = built_in_services()
    seen = set()
    for row in rows:
        name, host, aliases = row.split("\t")
        if (name.strip() != name or not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9 +\-]{0,35}", name)
                or name.casefold() in names):
            raise ValueError("Invalid directory name")
        names.add(name.casefold())
        if (host in seen or len(host) > 96 or host.rsplit(".", 1)[-1] in RESERVED
                or any(host == d or host.endswith("." + d) for d in domains)
                or any(part.startswith("xn--") for part in host.split("."))
                or not re.fullmatch(r"(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}", host)):
            raise ValueError("Invalid directory host")
        seen.add(host)
        labels = aliases.split("|")
        if len(labels) > 6:
            raise ValueError("Too many aliases")
        for label in labels:
            if (label.strip() != label or not re.fullmatch(r"[a-zа-яё0-9][a-zа-яё0-9 +\-]{0,39}", label)
                    or label.casefold() in names):
                raise ValueError("Invalid directory alias")
            names.add(label.casefold())
    return version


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
            if old != data and revision(old, existing=True) >= version:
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
