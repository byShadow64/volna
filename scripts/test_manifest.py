"""Offline publication tests. All GitHub requests are mocked."""
import base64
import hashlib
import json
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import call, patch

import publish_manifest as manifest

TAG = "v1.0.0"
HEAD, SIGNED = "a" * 40, "b" * 40
BRANCH = "release-manifests-v1"
REF = "refs/heads/" + BRANCH
PATH = "manifests/v1.0.0.txt"
HISTORY = f"commits?sha={BRANCH}&path={PATH}&per_page=1"
DATA = b"".join(b"0" * 64 + b"  " + name + b"\n" for name in
                (b"Volna-1.0.0-windows-amd64.zip", b"Volna.exe", b"app/Volna.Core.exe"))
DIGEST = hashlib.sha256(DATA).hexdigest()
ENV = {"GITHUB_REPOSITORY": "byShadow64/volna", "GITHUB_REF": "refs/tags/" + TAG,
       "GITHUB_REF_NAME": TAG, "GITHUB_SHA": HEAD, "MANIFEST": DIGEST}
MESSAGE = "Volna byShadow64/volna update v1.0.0 SHA256 " + DIGEST
AUTHOR = {"id": 41898282, "login": "github-actions[bot]", "type": "Bot"}
PAYLOAD = (f"tree {HEAD}\nparent {HEAD}\nauthor github-actions[bot] "
           "<41898282+github-actions[bot]@users.noreply.github.com> 1700000000 +0000\n"
           "committer GitHub <noreply@github.com> 1700000000 +0000\n\n" + MESSAGE)
PROOF = {"verified": True, "reason": "valid", "payload": PAYLOAD,
         "signature": "-----BEGIN PGP SIGNATURE-----\n\nmock\n=abcd\n-----END PGP SIGNATURE-----\n"}
COMMIT = {"sha": SIGNED, "author": AUTHOR, "commit": {"message": MESSAGE, "verification": PROOF}}
FILE = {"type": "file", "path": PATH, "encoding": "base64", "content": base64.encodebytes(DATA).decode()}
EXISTING = [{"sha": HEAD}, [{"ref": REF}]]


@patch.dict("os.environ", ENV)
@patch.object(manifest.Path, "read_bytes", return_value=DATA)
@patch.object(manifest, "github")
class ManifestTests(unittest.TestCase):
    @patch.object(manifest.time, "sleep")
    def test_create(self, sleep, github, read):
        github.side_effect = [{"sha": HEAD}, [{"ref": REF + "-extra"}], {}, [],
                              {"commit": {"sha": SIGNED}}, [], [COMMIT], FILE]
        with TemporaryDirectory() as folder:
            path = manifest.Path(folder) / "history.json"
            manifest.main(path)
            self.assertEqual(json.loads(path.read_text(encoding="utf-8")), [COMMIT])
        self.assertEqual(github.call_args_list, [
            call("commits/" + TAG), call("git/matching-refs/heads/" + BRANCH),
            call("git/refs", {"ref": REF, "sha": HEAD}), call(HISTORY),
            call("contents/" + PATH, {"branch": BRANCH, "message": MESSAGE,
                                      "content": base64.b64encode(DATA).decode()}),
            call(HISTORY), call(HISTORY), call(f"contents/{PATH}?ref={BRANCH}")])

    def test_rerun(self, github, read):
        github.side_effect = [*EXISTING, [COMMIT], FILE]
        manifest.main()
        self.assertEqual(github.call_args_list, [
            call("commits/" + TAG), call("git/matching-refs/heads/" + BRANCH),
            call(HISTORY), call(f"contents/{PATH}?ref={BRANCH}")])

    def test_wrong_context(self, github, read):
        for env in [{"GITHUB_REPOSITORY": "other/volna"}, {"GITHUB_REF": "refs/heads/main"},
                    {"GITHUB_SHA": ""}, {"MANIFEST": "0" * 64}] + [
                {"GITHUB_REF_NAME": tag, "GITHUB_REF": "refs/tags/" + tag}
                for tag in ("v0.9.9", "v1.01.0", "v1.0.0-rc", "v65535.0.0", "v1.0.1", "../x")]:
            with self.subTest(env=env), patch.dict("os.environ", env), self.assertRaises((ValueError, RuntimeError)):
                manifest.main()
        github.assert_not_called()

    def test_moved_tag(self, github, read):
        github.return_value = {"sha": SIGNED}
        with self.assertRaises(RuntimeError):
            manifest.main()
        github.assert_called_once_with("commits/" + TAG)

    def test_rerun_rejects_bad_proof_and_replacement(self, github, read):
        bad = [dict(COMMIT, author=a) for a in (None, dict(AUTHOR, id=1), dict(AUTHOR, login="other"),
                                                 dict(AUTHOR, type="User"))]
        bad.extend(dict(COMMIT, commit=dict(COMMIT["commit"], verification=p))
                   for p in (dict(PROOF, verified=False), dict(PROOF, reason="unsigned"),
                             dict(PROOF, signature=None), dict(PROOF, payload=PAYLOAD + "x")))
        bad.append(dict(COMMIT, commit=dict(COMMIT["commit"], message=MESSAGE + "\n")))
        for history, file in [([entry], FILE) for entry in bad] + [
                ([COMMIT, COMMIT], FILE), ([COMMIT], dict(FILE, content="YQ==")),
                ([COMMIT], dict(FILE, type="symlink"))]:
            github.reset_mock()
            github.side_effect = [*EXISTING, history, file]
            with self.subTest(history=history, file=file), self.assertRaises(RuntimeError):
                manifest.main()
            self.assertTrue(all(len(item.args) == 1 for item in github.call_args_list))

    def test_unexpected_publication(self, github, read):
        github.side_effect = [*EXISTING, [], {"commit": {"sha": HEAD}}, [COMMIT]]
        with TemporaryDirectory() as folder:
            path = manifest.Path(folder) / "history.json"
            with self.assertRaises(RuntimeError):
                manifest.main(path)
            self.assertFalse(path.exists())

    def test_refuse_stale_proof_file(self, github, read):
        github.side_effect = [*EXISTING, [COMMIT], FILE]
        with TemporaryDirectory() as folder:
            path = manifest.Path(folder) / "history.json"
            path.write_text("stale", encoding="utf-8")
            with self.assertRaises(FileExistsError):
                manifest.main(path)
            self.assertEqual(path.read_text(encoding="utf-8"), "stale")


if __name__ == "__main__":
    unittest.main()
