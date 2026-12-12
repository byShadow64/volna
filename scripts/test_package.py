"""Offline regression checks for the package verifier. Fixtures are inert byte strings."""
import io
import json
import tempfile
import unittest
import zipfile
from pathlib import Path

import check_package as package


TAG = "v0.2.8"
ZIP = "Volna-0.2.8-windows-amd64.zip"
BOT = dict(login="github-actions[bot]", type="Bot", id=41898282)
PE = b"MZ" + bytes(58) + b"\x40\0\0\0PE\0\0\x64\x86"


RESOURCE = ("VS_VERSION_INFO\0\0".encode("utf-16le")
            + bytes.fromhex("bd 04 ef fe 00 00 01 00 02 00 00 00 00 00 08 00"))


class PackageTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.metadata = self.root / "release.json"
        self.files = dict.fromkeys(package.FILES, b"document")
        self.files[package.CORE] = PE
        self.files[package.GUI] = PE + RESOURCE + package.digest(PE).encode("utf-16le")
        self.build()

    def build(self):
        buf = io.BytesIO()
        with zipfile.ZipFile(buf, "w", zipfile.ZIP_DEFLATED) as z:
            for name, content in self.files.items():
                z.writestr(name, content)
        archive = buf.getvalue()
        rows = [(ZIP, archive)] + [(n, self.files[n]) for n in (package.GUI, package.CORE)]
        self.sums = "".join(f"{package.digest(data)}  {name}\n" for name, data in rows).encode()
        assets = []
        for i, (name, data) in enumerate(((ZIP, archive), (package.SUMS, self.sums)), 2):
            (self.root / name).write_bytes(data)
            assets.append(dict(id=i, name=name, uploader=BOT, size=len(data), state="uploaded",
                               digest="sha256:" + package.digest(data), url=f"{package.API}/assets/{i}",
                               browser_download_url=f"{package.WEB}/download/{TAG}/{name}"))
        self.release = dict(id=1, author=BOT, draft=False, prerelease=False, assets=assets, tag_name=TAG,
                            url=package.API + "/1", html_url=package.WEB + "/tag/" + TAG)

    def verify(self):
        self.metadata.write_text(json.dumps(self.release), encoding="utf-8")
        return package.check(self.root, self.metadata, tag=TAG)

    def test_data_only(self):
        version, images = self.verify()
        self.assertEqual(version, "0.2.8")
        self.assertEqual(set(images), {package.GUI, package.CORE})
        self.assertFalse((self.root / package.GUI).exists())

    def test_origin(self):
        for key, value in (("draft", True), ("prerelease", True), ("author", dict(BOT, id=1)),
                           ("html_url", "https://example.invalid"), ("tag_name", "v0.2.9")):
            with self.subTest(key=key):
                original = self.release[key]
                self.release[key] = value
                self.assertRaises(ValueError, self.verify)
                self.release[key] = original

    def test_asset_metadata(self):
        for asset in self.release["assets"]:
            for key, value in (("digest", "sha256:" + "0" * 64), ("uploader", dict(BOT, type="User")),
                               ("browser_download_url", "https://example.invalid"), ("size", 0)):
                original = asset[key]
                asset[key] = value
                self.assertRaises(ValueError, self.verify)
                asset[key] = original

    def test_build_handoff(self):
        self.assertRaises(ValueError, package.check, self.root, manifest_digest="")
        self.assertRaises(ValueError, package.check, self.root, tag="v0.0.1")
        (self.root / ZIP).write_bytes(b"changed")
        self.assertRaises(ValueError, package.check, self.root)

    def test_empty_or_repeated_manifest(self):
        for data in (b"", self.sums + self.sums, self.sums.replace(b"app/Volna.Core.exe", b"Volna.exe")):
            (self.root / package.SUMS).write_bytes(data)
            self.assertRaises(ValueError, package.check, self.root)

    def test_unexpected_member(self):
        self.files["../other.exe"] = self.files.pop("README.md")
        self.build()
        self.assertRaises(ValueError, self.verify)

    def test_mislabeled_desktop(self):
        self.files[package.GUI] = self.files[package.GUI].replace(RESOURCE, RESOURCE[:-2] + b"\x07\0")
        self.build()
        self.assertRaises(ValueError, self.verify)

    def test_different_core_despite_matching_manifest(self):
        self.files[package.CORE] += b"other build"
        self.build()
        self.assertRaises(ValueError, self.verify)


if __name__ == "__main__":
    unittest.main()
