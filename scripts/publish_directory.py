"""Publish only the service data. The GitHub contents API signs the bot commit."""
import base64
import hashlib
import json
import os
from pathlib import Path
import re
import struct
import subprocess

REPO = "byShadow64/volna"
BRANCH = "catalog-v1"
TARGET = "catalog/verified.tsv"
FEED_BRANCH = "catalog-feed-v1"
FEED_TARGET = "catalog/response.bin"
OUTPUTS = {BRANCH: TARGET, FEED_BRANCH: FEED_TARGET}
MARK = f"Volna {REPO} directory v1 SHA256 "
DESKTOP = Path(__file__).resolve().parents[1] / "desktop" / "SurveyCatalog.cs"
RESERVED = {"arpa", "example", "exe", "home", "internal", "invalid", "lan", "local",
            "localhost", "onion", "test"}


def github(path, body=None):
    cmd = ["gh", "api", f"repos/{REPO}/{path}"]
    if body is not None:
        create = (path == "git/refs" and set(body) == {"ref", "sha"}
                  and body["ref"] in {"refs/heads/" + b for b in OUTPUTS})
        branch = body.get("branch")
        write = (branch in OUTPUTS and path == "contents/" + OUTPUTS[branch]
                 and set(body) in ({"branch", "message", "content"}, {"branch", "message", "content", "sha"}))
        if not (create or write):
            raise ValueError("Unexpected publication path or branch")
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


def response(commit, data, expected_sha):
    """Serialize the exact GitHub-signed evidence the desktop verifies offline."""
    message = MARK + hashlib.sha256(data).hexdigest()
    proof = commit["commit"]["verification"]
    author = commit["author"]
    payload = proof["payload"]
    armor = proof["signature"]
    header = (r"tree [a-f0-9]{40}\nparent [a-f0-9]{40}\n"
              r"author github-actions\[bot\] <41898282\+github-actions\[bot\]@users\.noreply\.github\.com> [0-9]{10} \+0000\n"
              r"committer GitHub <noreply@github\.com> [0-9]{10} \+0000")
    if (commit["sha"] != expected_sha or author["id"] != 41898282 or author["login"] != "github-actions[bot]"
            or commit["committer"]["login"] != "web-flow" or proof["verified"] is not True
            or proof["reason"] != "valid" or commit["commit"]["message"] != message
            or not isinstance(payload, str) or not re.fullmatch(header + r"\n\n" + re.escape(message), payload)
            or not isinstance(armor, str) or len(armor) > 1024 or not 0 < len(data) <= 12288):
        raise ValueError("Unverified catalog head")
    # Bind the signature and the unmodified signed payload to the exact Git
    # object reported by the branch ref. This is Git identity, not a substitute
    # for GitHub's verification or the pinned RSA verification in the client.
    metadata, text = payload.split("\n\n")
    raw = (metadata + "\ngpgsig " + armor.replace("\n", "\n ") + "\n\n" + text).encode()
    if hashlib.sha1(b"commit %d\0" % len(raw) + raw, usedforsecurity=False).hexdigest() != expected_sha:
        raise ValueError("Catalog proof does not match the published Git object")
    lines = armor.rstrip("\n").split("\n")
    if (len(lines) < 5 or lines[:2] != ["-----BEGIN PGP SIGNATURE-----", ""]
            or lines[-1] != "-----END PGP SIGNATURE-----" or not re.fullmatch(r"=[A-Za-z0-9+/]{4}", lines[-2])):
        raise ValueError("Invalid PGP armor")
    packet = base64.b64decode("".join(lines[2:-2]), validate=True)
    if not (540 <= len(packet) <= 543 and packet[:3] == bytes((0xC2, 0xC1, len(packet) - 451))
            and packet[3:11] == bytes.fromhex("0400010800100502")
            and packet[15:27] == bytes.fromhex("0910b5690eeebb9521940000")):
        raise ValueError("Unsupported GitHub signing key or packet")
    plain = payload.encode("utf-8")
    return struct.pack("<HH", len(plain), len(packet)) + plain + packet + data


def write_output(branch, head, data, message, source):
    path = OUTPUTS[branch]
    ref = "refs/heads/" + branch
    refs = github("git/matching-refs/heads/" + branch)
    if not any(r["ref"] == ref for r in refs):
        github("git/refs", {"ref": ref, "sha": head})
    files = github(f"contents/catalog?ref={branch}")
    body = {"branch": branch, "message": message, "content": base64.b64encode(data).decode()}
    for f in files:
        if f["path"] != path:
            continue
        old = base64.b64decode(github(f"contents/{path}?ref={branch}")["content"])
        if old == data:
            return None
        if branch == FEED_BRANCH:
            n, m = struct.unpack_from("<HH", old)
            if not (0 < n <= 1024 and 540 <= m <= 543):
                raise ValueError("Malformed previous catalog response")
            old = old[4 + n + m:]
        if old != source and revision(old, existing=True) >= revision(source):
            raise ValueError("Increase the directory version before publishing changes")
        body["sha"] = f["sha"]
    published = github("contents/" + path, body)
    return published["commit"]["sha"]


def main():
    if os.environ.get("GITHUB_REPOSITORY") != REPO or os.environ.get("GITHUB_REF") != "refs/heads/main":
        raise RuntimeError("Run via the repository workflow on main")
    data = Path("catalog/services.tsv").read_bytes()
    version = revision(data)
    head = github("git/ref/heads/main")["object"]["sha"]
    if head != os.environ["GITHUB_SHA"]:
        raise RuntimeError("A newer main revision is available")
    published = write_output(BRANCH, head, data, MARK + hashlib.sha256(data).hexdigest(), data)
    # A previous run might have published only the TSV. Recheck the latest
    # signed commit even when the file is unchanged, and repair a missing feed.
    sha = github("git/ref/heads/" + BRANCH)["object"]["sha"]
    if published is not None and published != sha:
        raise RuntimeError("Catalog branch moved during publication")
    binary = response(github("commits/" + sha), data, sha)
    write_output(FEED_BRANCH, head, binary, "Verified Volna directory " + sha, data)
    print("Verified catalog", version, sha, "feed SHA-256", hashlib.sha256(binary).hexdigest())


if __name__ == "__main__":
    main()
