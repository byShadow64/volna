"""Offline publication checks. No GitHub writes or network calls."""
import base64
import hashlib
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
    @patch.object(catalog, "github")
    def test_publish_checks(self, github):
        data = Path("catalog/services.tsv").read_bytes()
        mark = catalog.MARK + hashlib.sha256(data).hexdigest()
        branch = [{"ref": "refs/heads/" + catalog.BRANCH}]
        head = {"object": {"sha": "head"}}
        files = [{"path": catalog.TARGET, "sha": "old"}]
        for old in (data, (HEADER.replace("1\n", "999999999\n") + ROW).encode()):
            github.side_effect = [head, branch, files, {"content": base64.b64encode(old).decode()}]
            if old == data:
                catalog.main()
            else:
                with self.assertRaises(ValueError):
                    catalog.main()
        github.side_effect = [{"object": {"sha": "unexpected"}}]
        with self.assertRaises(RuntimeError):
            catalog.main()
        for valid in (False, True):
            proof = {"verified": valid, "reason": "valid"}
            result = {"sha": "signed", "author": {"id": 41898282}, "commit": {"message": mark, "verification": proof}}
            github.side_effect = [head, branch, [], {"commit": {"sha": "signed"}}, result]
            if valid:
                catalog.main()
            else:
                with self.assertRaises(RuntimeError):
                    catalog.main()


if __name__ == "__main__":
    unittest.main()
