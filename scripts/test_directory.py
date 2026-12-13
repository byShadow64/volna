"""Offline publication checks. No GitHub writes or network calls."""
import base64
import hashlib
import re
import struct
import textwrap
from copy import deepcopy
from pathlib import Path
import unittest
from unittest.mock import patch

import publish_directory as catalog

HEADER = "volna-directory-v1\t1\n"
ROW = "Python\tdocs.python.org\tcpython|питон\n"


class DirectoryTests(unittest.TestCase):
    def test_sites(self):
        names, domains = catalog.built_in_services()
        self.assertIn("discord desktop", names)
        self.assertIn("chatgpt.com", domains)
        self.assertEqual(catalog.revision((HEADER + ROW).encode()), 1)
        self.assertGreaterEqual(catalog.revision(Path("catalog/services.tsv").read_bytes()), 1)

    def test_unsafe_fields(self):
        bad_rows = [ROW * 2, ROW + "Extra\tdocs.python.org\tother\n", ROW + "Other\twww.python.org\tпитон\n",
                    ROW.replace("Python", "Discord"), ROW.replace("cpython", "chatgpt desktop"),
                    ROW.replace("питон", "powershell.exe"), ROW.replace("питон", "node|a|b|c|d|e"),
                    ROW.replace("питон", "hidden\u202e"), ROW.replace("Python", "a" * 37)]
        for host in ("127.0.0.1", "localhost", "svc.lan", "x.exe", "docs.github.com", "discord.com",
                     "bad..net", "foo.local", "xn--demo.com", "x.net:8080", "*.net", "foo.com/path",
                     "A.com", "a.net?q=s", "a@b.net", "foo.-bad.net", "a" * 50 + "." + "b" * 49 + ".net"):
            bad_rows.append(ROW.replace("docs.python.org", host))
        for row in bad_rows:
            with self.subTest(row=row), self.assertRaises(ValueError):
                catalog.revision((HEADER + row).encode())

    def test_format(self):
        for text in ("", HEADER, HEADER + ROW + "\n", HEADER + ROW.strip(), HEADER.replace("1\n", "01\n") + ROW,
                     HEADER.replace("1\n", "1000000000\n") + ROW, HEADER + ROW.replace("\n", "\r\n"),
                     HEADER + ROW.replace("\n", "\u2028") + "Other\twww.python.org\tother\n",
                     HEADER + ROW * 65, HEADER + ROW * 500):
            with self.subTest(prefix=text[:48]), self.assertRaises(ValueError):
                catalog.revision(text.encode())

    def test_existing_revision(self):
        # Old entries can have become built-in services.
        prior = (HEADER + "Discord\tdiscord.com\tchat\n").encode()
        self.assertEqual(catalog.revision(prior, existing=True), 1)
        with self.assertRaises(ValueError):
            catalog.revision(prior)


@patch.dict("os.environ", {"GITHUB_REPOSITORY": catalog.REPO, "GITHUB_REF": "refs/heads/main",
                           "GITHUB_SHA": "head"})
class ResponseTests(unittest.TestCase):
    def setUp(self):
        # Reuse the real, cryptographically verified desktop test vector.
        fixture = Path("scripts/check-media.ps1").read_text("utf-8-sig")
        fields = re.findall(r"\$fields\[[012]\] = \[Convert\]::FromBase64String\('([^']+)'\)", fixture)
        self.payload, self.packet, self.data = (base64.b64decode(v, validate=True) for v in fields[:3])
        self.sha = "bbfa083102d914fc13bfcd5adbde34981a082807"
        signature = ("-----BEGIN PGP SIGNATURE-----\n\n" + textwrap.fill(fields[1], 64)
                     + "\n=MJKq\n-----END PGP SIGNATURE-----\n")
        proof = {"verified": True, "reason": "valid", "signature": signature, "payload": self.payload.decode()}
        self.commit = {"sha": self.sha, "author": {"id": 41898282, "login": "github-actions[bot]"},
                       "committer": {"login": "web-flow"},
                       "commit": {"message": catalog.MARK + hashlib.sha256(self.data).hexdigest(),
                                  "verification": proof}}
        self.raw = struct.pack("<HH", len(self.payload), len(self.packet)) + self.payload + self.packet + self.data

    def test_binary(self):
        binary = catalog.response(self.commit, self.data, self.sha)
        self.assertEqual(self.raw, binary)
        self.assertEqual(hashlib.sha256(binary).hexdigest(),
                         "4fdc1550987b67e65e241bc3b165c407529d4dd94942b3724363fb0a97c40c52")

    def test_reject_tampering(self):
        for path, value in (("author.id", 42), ("author.login", "fake"), ("committer.login", "fake"),
                            ("sha", "old"), ("commit.message", "modified"), ("commit.verification.verified", False),
                            ("commit.verification.reason", "unknown_key"), ("commit.verification.payload", "wrong"),
                            ("commit.verification.signature",
                             self.commit["commit"]["verification"]["signature"].replace("wsFcBA", "wsFcBB"))):
            faulty = deepcopy(self.commit)
            obj = faulty
            keys = path.split(".")
            for key in keys[:-1]:
                obj = obj[key]
            obj[keys[-1]] = value
            with self.subTest(path=path), self.assertRaises(ValueError):
                catalog.response(faulty, self.data, self.sha)
        with self.assertRaises(ValueError):
            catalog.response(self.commit, self.data + b"\n", self.sha)
        with self.assertRaises(ValueError):
            catalog.response(self.commit, self.data, "stale")

    def publish(self, files, missing=(), stale=False):
        self.writes = []

        def mock(path, body=None):
            if body is not None:
                self.writes.append((path, body))
                if path == "git/refs":
                    return {}
                return {"commit": {"sha": "moved" if stale else self.sha}}
            if path == "git/ref/heads/main":
                return {"object": {"sha": "head"}}
            if path == "git/ref/heads/" + catalog.BRANCH:
                return {"object": {"sha": self.sha}}
            if path == "commits/" + self.sha:
                return self.commit
            for branch, target in catalog.OUTPUTS.items():
                if path == "git/matching-refs/heads/" + branch:
                    return [] if branch in missing else [{"ref": "refs/heads/" + branch}]
                if path == f"contents/catalog?ref={branch}":
                    return [{"path": target, "sha": "previous"}] if branch in files else []
                if path == f"contents/{target}?ref={branch}":
                    return {"content": base64.b64encode(files[branch]).decode()}
            self.fail(path)

        with patch.object(catalog, "github", side_effect=mock), patch.object(Path, "read_bytes", return_value=self.data):
            catalog.main()

    def test_repair_missing_feed(self):
        self.publish({catalog.BRANCH: self.data}, missing=[catalog.FEED_BRANCH])
        self.assertEqual(len(self.writes), 2)
        (ref, body), (path, content) = self.writes
        self.assertEqual((ref, body["ref"]), ("git/refs", "refs/heads/catalog-feed-v1"))
        self.assertEqual((path, content["branch"]), ("contents/catalog/response.bin", "catalog-feed-v1"))
        self.assertEqual(base64.b64decode(content["content"]), self.raw)

    def test_publication_and_idempotence(self):
        self.publish({})
        self.assertEqual([body["branch"] for path, body in self.writes], ["catalog-v1", "catalog-feed-v1"])
        self.publish({catalog.BRANCH: self.data, catalog.FEED_BRANCH: self.raw})
        self.assertEqual(self.writes, [])
        self.commit["commit"]["verification"]["verified"] = False
        with self.assertRaises(ValueError):
            self.publish({catalog.BRANCH: self.data})
        self.assertEqual(self.writes, [])

    def test_revision_and_head_checks(self):
        newer = self.data.replace(b"v1\t1\n", b"v1\t2\n")
        for files in ({catalog.BRANCH: newer}, {catalog.BRANCH: self.data + b"\n"},
                      {catalog.BRANCH: self.data, catalog.FEED_BRANCH: self.raw[:-len(self.data)] + newer}):
            with self.assertRaises(ValueError):
                self.publish(files)
            self.assertEqual(self.writes, [])
        with self.assertRaises(RuntimeError):
            self.publish({}, stale=True)
        self.assertEqual(len(self.writes), 1)
        with patch.dict("os.environ", {"GITHUB_SHA": "unexpected"}), self.assertRaises(RuntimeError):
            self.publish({})
        self.assertEqual(self.writes, [])

    @patch.object(catalog.subprocess, "check_output")
    def test_publication_paths(self, call):
        for branch, path in (("main", catalog.TARGET), (catalog.BRANCH, catalog.FEED_TARGET),
                             (catalog.FEED_BRANCH, "README.md"), (catalog.FEED_BRANCH, "../catalog/response.bin")):
            with self.assertRaises(ValueError):
                catalog.github("contents/" + path, {"branch": branch, "content": "", "message": "test"})
        with self.assertRaises(ValueError):
            catalog.github("git/refs", {"ref": "refs/heads/main", "sha": "changed"})
        call.assert_not_called()


if __name__ == "__main__":
    unittest.main()
