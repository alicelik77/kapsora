#!/usr/bin/env python3
"""Verify a customer-test release and optionally extract it into an empty stage.

Only Python's standard library is required. The archive is copied to a private
temporary file before inspection, so verification and extraction use identical
bytes even if the supplied path changes during installation.
"""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import sys
import tarfile
import tempfile


BINARIES = frozenset(f"bin/{name}" for name in ("api", "worker", "scheduler", "migrate", "seed", "keygen"))
APPS = ("backoffice", "provider", "member")
DEPLOY_FILES = frozenset(
    "deploy/" + name for name in (
        "install.sh", "verify_customer_test_release.py",
        "systemd/kapsora-api.service", "systemd/kapsora-worker.service",
        "systemd/kapsora-scheduler.service", "systemd/kapsora-migrate.service",
        "systemd/minio.service", "nginx/kapsora.conf",
        "nginx/snippets/kapsora-proxy.conf", "caddy/Caddyfile",
    )
)
MAX_ARCHIVE = 2 * 1024**3
MAX_UNPACKED = 4 * 1024**3
MAX_FILE = 1024**3
MAX_MANIFEST = 8 * 1024**2
MAX_MEMBERS = 100_000
CHUNK = 1024 * 1024
HEX64 = re.compile(r"[0-9a-fA-F]{64}\Z")


class InvalidRelease(Exception):
    pass


def fail(message):
    raise InvalidRelease(message)


def checksum_from_sidecar(path, archive_name):
    try:
        with open(path, "rb") as stream:
            content = stream.read(4097)
    except OSError as exc:
        fail(f"cannot read checksum sidecar: {exc.strerror or exc}")
    if len(content) > 4096:
        fail("checksum sidecar is too large")
    try:
        line = content.decode("ascii")
    except UnicodeDecodeError:
        fail("checksum sidecar is not ASCII")
    if line.endswith("\r\n"):
        line = line[:-2]
    elif line.endswith("\n"):
        line = line[:-1]
    if "\n" in line or "\r" in line:
        fail("checksum sidecar must contain one line")
    match = re.fullmatch(r"([0-9a-fA-F]{64}) [ *](.+)", line)
    if not match or match.group(2) != archive_name:
        fail("checksum sidecar must name the supplied archive")
    return match.group(1).lower()


def safe_path(name):
    if not isinstance(name, str) or not name or len(name.encode("utf-8")) > 4096:
        fail("invalid archive path")
    if name.startswith("/") or "\\" in name or "\x00" in name:
        fail(f"unsafe archive path: {name!r}")
    parts = name.split("/")
    if any(part in ("", ".", "..") or ":" in part or part.endswith((".", " ")) for part in parts):
        fail(f"unsafe archive path: {name!r}")
    reserved = re.compile(r"(?:CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])(?:\..*)?\Z", re.IGNORECASE)
    if any(reserved.fullmatch(part) for part in parts):
        fail(f"nonportable archive path: {name!r}")
    if parts[0] not in ("bin", "web", "deploy", "manifest.json"):
        fail(f"unexpected archive path: {name!r}")
    return parts


def allowed_file(name):
    parts = name.split("/")
    forbidden_names = {"node_modules", ".git", "accounts.json", "credentials.json", "mockserviceworker.js"}
    forbidden_suffixes = (".pem", ".key", ".p8", ".p12", ".pfx", ".der", ".jks", ".keystore", ".kdbx", ".sql", ".sqlite", ".db", ".dump", ".bak")
    if any(part.lower() in forbidden_names or re.search(r"\.env(?:\.|$)", part, re.IGNORECASE) or part.lower().endswith(forbidden_suffixes) for part in parts):
        return False
    if name == "manifest.json" or name in BINARIES or name in DEPLOY_FILES:
        return True
    return len(parts) >= 3 and parts[0] == "web" and parts[1] in APPS


def unique_pairs(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            fail(f"duplicate manifest key: {key}")
        result[key] = value
    return result


def read_manifest(data):
    try:
        manifest = json.loads(data.decode("utf-8"), object_pairs_hook=unique_pairs)
    except (UnicodeDecodeError, ValueError) as exc:
        fail(f"invalid manifest JSON: {exc}")
    if not isinstance(manifest, dict) or type(manifest.get("schema")) is not int or manifest["schema"] != 1 or manifest.get("kind") != "customer-test":
        fail("unsupported manifest schema or kind")
    build = manifest.get("build")
    if not isinstance(build, dict) or (build.get("goos"), build.get("goarch"), build.get("cgoEnabled")) != ("linux", "amd64", "0"):
        fail("manifest target must be linux/amd64 with CGO disabled")
    rows = manifest.get("files")
    if not isinstance(rows, list) or len(rows) > MAX_MEMBERS:
        fail("invalid manifest file list")
    files = {}
    for row in rows:
        if not isinstance(row, dict) or set(row) != {"path", "sha256", "bytes"}:
            fail("invalid manifest file entry")
        name, digest, size = row["path"], row["sha256"], row["bytes"]
        safe_path(name)
        if name == "manifest.json" or not allowed_file(name) or name in files:
            fail(f"invalid or duplicate manifest path: {name!r}")
        if not isinstance(digest, str) or not HEX64.fullmatch(digest) or type(size) is not int or size < 0 or size > MAX_FILE:
            fail(f"invalid manifest hash or size: {name!r}")
        files[name] = (digest.lower(), size)
    return files


def inspect_tar(pinned, legacy_rc1=False):
    files = {}
    names = set()
    portable_names = set()
    directories = set()
    total = 0
    manifest_data = None
    try:
        pinned.seek(0)
        with tarfile.open(fileobj=pinned, mode="r:gz") as tar:
            for member in tar:
                if len(names) >= MAX_MEMBERS:
                    fail("archive has too many members")
                name = member.name.rstrip("/") if member.isdir() else member.name
                safe_path(name)
                if name in names:
                    fail(f"duplicate archive path: {name!r}")
                portable_name = name.casefold()
                if portable_name in portable_names:
                    fail(f"case-colliding archive path: {name!r}")
                names.add(name)
                portable_names.add(portable_name)
                if member.isdir():
                    directories.add(name)
                    continue
                if member.type not in (tarfile.REGTYPE, tarfile.AREGTYPE) or not allowed_file(name):
                    fail(f"unsafe archive member: {name!r}")
                if member.mode & 0o6000 or (member.mode & 0o111 and name not in BINARIES and name not in {"deploy/install.sh", "deploy/verify_customer_test_release.py"}):
                    fail(f"unexpected executable or privileged mode: {name!r}")
                if member.pax_headers and any(key.startswith("GNU.sparse") for key in member.pax_headers):
                    fail(f"sparse archive member: {name!r}")
                limit = MAX_MANIFEST if name == "manifest.json" else MAX_FILE
                if member.size < 0 or member.size > limit:
                    fail(f"archive member too large: {name!r}")
                total += member.size
                if total > MAX_UNPACKED:
                    fail("archive expands beyond limit")
                stream = tar.extractfile(member)
                if stream is None:
                    fail(f"unreadable archive member: {name!r}")
                digest = hashlib.sha256()
                data = bytearray() if name == "manifest.json" else None
                read = 0
                while True:
                    chunk = stream.read(CHUNK)
                    if not chunk:
                        break
                    read += len(chunk)
                    if read > limit or read > member.size:
                        fail(f"archive member exceeds declared size: {name!r}")
                    digest.update(chunk)
                    if data is not None:
                        data.extend(chunk)
                if read != member.size:
                    fail(f"truncated archive member: {name!r}")
                if data is not None:
                    manifest_data = bytes(data)
                else:
                    files[name] = (digest.hexdigest(), read)
    except (OSError, EOFError, tarfile.TarError) as exc:
        fail(f"invalid archive: {exc}")
    if manifest_data is None:
        fail("archive lacks manifest.json")
    for name in names:
        parts = name.split("/")
        if name in directories and not any(other.startswith(name + "/") for other in files):
            fail(f"empty or unrelated archive directory: {name!r}")
        if any("/".join(parts[:index]) in files or "/".join(parts[:index]) == "manifest.json" for index in range(1, len(parts))):
            fail(f"file used as archive directory: {name!r}")
    expected = read_manifest(manifest_data)
    if files != expected:
        fail("manifest file set, hashes, or sizes differ from archive")
    required_deploy = DEPLOY_FILES - ({"deploy/verify_customer_test_release.py"} if legacy_rc1 else set())
    required = BINARIES | required_deploy | frozenset(f"web/{app}/index.html" for app in APPS)
    missing = required - files.keys()
    if missing:
        fail(f"required payload missing: {sorted(missing)[0]}")
    for app in APPS:
        if not any(name.startswith(f"web/{app}/assets/") for name in files):
            fail(f"web/{app} lacks assets")
    for name in BINARIES:
        if not elf_header(pinned, name):
            fail(f"binary is not Linux amd64 ELF: {name}")
    return files


def elf_header(pinned, path):
    pinned.seek(0)
    with tarfile.open(fileobj=pinned, mode="r:gz") as tar:
        member = tar.getmember(path)
        header = tar.extractfile(member).read(20)
    return len(header) == 20 and header[:6] == b"\x7fELF\x02\x01" and header[18:20] == b"\x3e\x00"


def extract_to_stage(pinned, stage):
    stage = Path(stage)
    try:
        info = stage.lstat()
        if not stat.S_ISDIR(info.st_mode) or (os.name == "nt" and info.st_file_attributes & stat.FILE_ATTRIBUTE_REPARSE_POINT) or (os.name != "nt" and info.st_uid != os.geteuid()):
            fail("stage must be a caller-owned directory")
        if any(stage.iterdir()):
            fail("stage must be empty")
        if os.name != "nt" and info.st_mode & 0o022:
            fail("stage must not be group or world writable")
    except OSError as exc:
        fail(f"cannot use stage: {exc.strerror or exc}")
    try:
        pinned.seek(0)
        with tarfile.open(fileobj=pinned, mode="r:gz") as tar:
            for member in tar:
                name = member.name.rstrip("/") if member.isdir() else member.name
                target = stage.joinpath(*name.split("/"))
                target.parent.mkdir(parents=True, exist_ok=True)
                if member.isdir():
                    target.mkdir(exist_ok=True)
                    continue
                flags = os.O_WRONLY | os.O_CREAT | os.O_EXCL
                if hasattr(os, "O_NOFOLLOW"):
                    flags |= os.O_NOFOLLOW
                with os.fdopen(os.open(target, flags, 0o600), "wb") as out:
                    stream = tar.extractfile(member)
                    remaining = member.size
                    while remaining:
                        chunk = stream.read(min(CHUNK, remaining))
                        if not chunk:
                            fail(f"truncated archive member: {name!r}")
                        out.write(chunk)
                        remaining -= len(chunk)
                os.chmod(target, 0o755 if name in BINARIES or name == "deploy/install.sh" or name == "deploy/verify_customer_test_release.py" else 0o644)
    except (OSError, EOFError, tarfile.TarError) as exc:
        fail(f"cannot extract verified archive: {exc}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive")
    checksums = parser.add_mutually_exclusive_group()
    checksums.add_argument("--sha256", help="expected archive SHA-256")
    checksums.add_argument("--sha256-file", help="sha256sum-format sidecar")
    parser.add_argument("--stage", help="empty, caller-owned directory to extract into")
    parser.add_argument("--legacy-rc1", action="store_true", help="verify old RC1 without packaged verifier; cannot stage for installation")
    args = parser.parse_args()
    if args.legacy_rc1 and args.stage:
        parser.error("--legacy-rc1 is verification-only")
    archive = Path(args.archive)
    expected = args.sha256.lower() if args.sha256 else checksum_from_sidecar(args.sha256_file or str(archive) + ".sha256", archive.name)
    if not HEX64.fullmatch(expected):
        fail("expected SHA-256 must be 64 hexadecimal characters")
    digest = hashlib.sha256()
    count = 0
    try:
        with archive.open("rb") as source, tempfile.TemporaryFile() as pinned:
            while True:
                chunk = source.read(CHUNK)
                if not chunk:
                    break
                count += len(chunk)
                if count > MAX_ARCHIVE:
                    fail("archive exceeds compressed size limit")
                pinned.write(chunk)
                digest.update(chunk)
            if digest.hexdigest() != expected:
                fail("archive SHA-256 mismatch")
            inspect_tar(pinned, args.legacy_rc1)
            if args.stage:
                extract_to_stage(pinned, args.stage)
    except OSError as exc:
        fail(f"cannot read archive: {exc.strerror or exc}")
    print("customer-test release verified" + (" and staged" if args.stage else ""))


if __name__ == "__main__":
    try:
        main()
    except InvalidRelease as exc:
        print(f"release verification failed: {exc}", file=sys.stderr)
        sys.exit(1)
