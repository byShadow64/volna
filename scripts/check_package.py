"""Verify a Volna Windows ZIP as data, without loading either executable."""
import argparse
import hashlib
import io
import json
import re
import struct
import zipfile
from pathlib import Path


API = "https://api.github.com/repos/byShadow64/volna/releases"
WEB = "https://github.com/byShadow64/volna/releases"
MIB = 1024 * 1024
SUMS = "SHA256SUMS.txt"
GUI, CORE = "Volna.exe", "app/Volna.Core.exe"
FILES = {
    GUI, CORE, "README.md", "THIRD_PARTY.md", "CHANGELOG.md", "SECURITY.md", "CONTRIBUTING.md",
    "licenses/go.txt", "licenses/winws2-notices.txt", "licenses/zapret2.txt",
    "docs/panel.png", "docs/dns.png", "docs/dark.png", "docs/volna.svg", "docs/ARCHITECTURE.md",
}


def require(ok, message):
    if not ok:
        raise ValueError(message)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def read(path, limit):
    with path.open("rb") as stream:
        data = stream.read(limit + 1)
    require(0 < len(data) <= limit, "Unexpected file size")
    return data


def verify_metadata(release, tag, assets):
    """Match both downloaded files to the official release API response."""
    def actions(actor):
        return (actor["login"] == "github-actions[bot]" and actor["id"] == 41898282
                and actor["type"] == "Bot")

    require(release["tag_name"] == tag and release["draft"] is False and release["prerelease"] is False
            and release["id"] > 0 and release["url"] == f"{API}/{release['id']}"
            and release["html_url"] == f"{WEB}/tag/{tag}" and actions(release["author"]),
            "Unexpected GitHub release or author")
    entries = release["assets"]
    require(len(entries) == 2 and {a["name"] for a in entries} == set(assets)
            and entries[0]["id"] != entries[1]["id"], "Unexpected release asset list")
    for item in entries:
        name = item["name"]
        data = assets[name]
        require(actions(item["uploader"]) and item["state"] == "uploaded"
                and item["id"] > 0 and item["url"] == f"{API}/assets/{item['id']}"
                and item["browser_download_url"] == f"{WEB}/download/{tag}/{name}"
                and item["size"] == len(data) and item["digest"] == "sha256:" + digest(data),
                "Release asset or digest mismatch")


def verify_zip(data, expected, version):
    # Bound the central directory before the ZIP reader allocates its entries.
    require(len(data) > 22, "Truncated ZIP")
    end = struct.unpack_from("<4s4H2LH", data, len(data) - 22)
    require(end[:5] == (b"PK\x05\x06", 0, 0, len(FILES), len(FILES)) and end[7] == 0
            and end[5] <= 65536 and end[6] + end[5] == len(data) - 22, "Invalid ZIP directory")
    images = {}
    remaining = 48 * MIB
    with zipfile.ZipFile(io.BytesIO(data)) as archive:
        entries = archive.infolist()
        require(len(entries) == len(FILES) and set(archive.namelist()) == FILES,
                "Unexpected, missing or repeated ZIP entry")
        for entry in entries:
            name = entry.filename
            require(name == entry.orig_filename and not entry.external_attr & 0x410
                    and entry.external_attr >> 28 in (0, 8) and entry.compress_type == zipfile.ZIP_DEFLATED
                    and 0 < entry.file_size <= remaining, "Invalid ZIP member")
            remaining -= entry.file_size
            content = archive.read(entry)  # Check the local header and CRC even for documents.
            require(len(content) == entry.file_size, "Truncated ZIP member")
            if name in (GUI, CORE):
                require(64 <= len(content) <= (8 if name == GUI else 32) * MIB and digest(content) == expected[name],
                        "Executable digest or size mismatch")
                pe = struct.unpack_from("<I", content, 60)[0]
                require(content[:2] == b"MZ" and pe >= 64 and content[pe:pe+6] == b"PE\0\0\x64\x86",
                        "Expected an x64 PE image")
                images[name] = content
    # Roslyn emits a VS_FIXEDFILEINFO resource with version X.Y.Z.0. This
    # consistency check catches a mislabeled pair without loading the assembly.
    major, minor, patch = map(int, version.split("."))
    marker = "VS_VERSION_INFO\0\0".encode("utf-16le") + struct.pack(
        "<4I", 0xFEEF04BD, 0x10000, major << 16 | minor, patch << 16)
    require(marker in images[GUI], "Desktop file version differs from the release")
    require(expected[CORE].encode("utf-16le") in images[GUI], "Desktop is missing the embedded core digest")
    return images


def check(directory, metadata=None, manifest_digest=None, tag=None):
    sums = read(directory / SUMS, 4096)
    if manifest_digest is not None:
        require(digest(sums) == manifest_digest, "Checksums differ from the build job")
    rows = sums.decode("ascii").split("\n")
    require(len(rows) == 4 and rows[-1] == "", "Expected three checksum lines")
    expected = {}
    for row in rows[:3]:
        checksum, _, name = row.partition("  ")
        require(re.fullmatch("[0-9a-f]{64}", checksum) and name not in expected, "Invalid or repeated checksum")
        expected[name] = checksum
    name = next(iter(expected))
    match = re.fullmatch(r"Volna-([0-9]+\.[0-9]+\.[0-9]+)-windows-amd64\.zip", name)
    require(match and list(expected) == [name, GUI, CORE], "Unexpected checksum names")
    version = match[1]
    require(all(int(n) < 65535 and str(int(n)) == n for n in version.split("."))
            and (tag is None or tag == "v" + version), "Wrong release version")
    archive = read(directory / name, 24 * MIB)
    require(digest(archive) == expected[name], "ZIP digest mismatch")
    if metadata is not None:
        verify_metadata(json.loads(read(metadata, 256 * 1024)), "v" + version, {name: archive, SUMS: sums})
    return version, verify_zip(archive, expected, version)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path, nargs="?", default=Path("dist"))
    parser.add_argument("--metadata", type=Path, help="Official GitHub release API JSON")
    parser.add_argument("--manifest-sha256", help="Expected SHA256SUMS.txt digest from the package job")
    parser.add_argument("--tag", help="Expected version tag")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--stage", action="store_true", help="Write only the verified images for Windows tests")
    mode.add_argument("--compare-build", action="store_true", help="Compare ZIP members to both build outputs")
    args = parser.parse_args()
    version, images = check(args.directory, args.metadata, args.manifest_sha256, args.tag)
    if args.stage:
        require(args.metadata is not None or args.manifest_sha256 is not None, "Missing source for verification")
        (args.directory / "app").mkdir()
        for name, data in images.items():
            with (args.directory / name).open("xb") as stream:
                stream.write(data)
    if args.compare_build:
        for name, data in images.items():
            require(read(args.directory / name, len(data)) == data, "Build output differs from ZIP")
    print(f"Verified v{version} ZIP layout, SHA256 checksums and paired Windows images.")


if __name__ == "__main__":
    main()
