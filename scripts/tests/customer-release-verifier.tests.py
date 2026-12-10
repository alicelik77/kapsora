"""Independent, fixture-only checks for the customer release preflight.

Run with: python scripts/tests/customer-release-verifier.tests.py
No build, package manager, service, or database is started.
"""

from __future__ import annotations

import hashlib
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[2]
VERIFIER = ROOT / "deploy" / "verify_customer_test_release.py"
BINS = ("api", "worker", "scheduler", "migrate", "seed", "keygen")
APPS = ("backoffice", "provider", "member")
DEPLOY = (
    "install.sh",
    "verify_customer_test_release.py",
    "systemd/kapsora-api.service",
    "systemd/kapsora-worker.service",
    "systemd/kapsora-scheduler.service",
    "systemd/kapsora-migrate.service",
    "systemd/minio.service",
    "nginx/kapsora.conf",
    "nginx/snippets/kapsora-proxy.conf",
    "caddy/Caddyfile",
)


def elf() -> bytes:
    header = bytearray(64)
    header[:6] = b"\x7fELF\x02\x01"
    header[16:20] = b"\x02\x00\x3e\x00"  # executable, x86-64, little endian
    return bytes(header)


def payload() -> dict[str, bytes]:
    files = {f"bin/{name}": elf() for name in BINS}
    for app in APPS:
        files[f"web/{app}/index.html"] = b"<!doctype html><html></html>"
        files[f"web/{app}/assets/app.js"] = b"console.log('release');"
    for name in DEPLOY:
        files[f"deploy/{name}"] = b"fixture deploy asset\n"
    return files


def manifest_for(files: dict[str, bytes]) -> dict:
    return {
        "schema": 1,
        "kind": "customer-test",
        "version": "fixture-1",
        "builtAtUtc": "2026-10-18T00:00:00Z",
        "source": {"revision": "0" * 40, "sourceSha256": "0" * 64,
                   "sourceFileCount": 1, "dirty": False, "status": []},
        "build": {"goos": "linux", "goarch": "amd64", "cgoEnabled": "0",
                  "webMode": "production", "apiMock": "false", "singleSignIn": "true",
                  "basePaths": {"backoffice": "/", "provider": "/portal/", "member": "/uye/"},
                  "tools": {"go": "go fixture", "node": "node fixture", "pnpm": "pnpm fixture"}},
        "files": [
            {"path": name, "sha256": hashlib.sha256(data).hexdigest(), "bytes": len(data)}
            for name, data in sorted(files.items())
        ],
    }


def archive(path: Path, files: dict[str, bytes], manifest: dict | None = None,
            extras: list[tuple[str, bytes | None, str]] | None = None) -> None:
    """Write tar members, including explicit parent directories like the packager."""
    records = dict(files)
    records["manifest.json"] = json.dumps(manifest if manifest is not None else manifest_for(files)).encode()
    with tarfile.open(path, "w:gz") as tar:
        dirs = sorted({part for name in records for part in parent_dirs(name)},
                      key=lambda name: (name.count("/"), name))
        for name in dirs:
            member = tarfile.TarInfo(name + "/")
            member.type = tarfile.DIRTYPE
            member.mode = 0o755
            tar.addfile(member)
        for name, data in records.items():
            member = tarfile.TarInfo(name)
            member.size = len(data)
            member.mode = 0o755 if name.startswith("bin/") else 0o644
            tar.addfile(member, io.BytesIO(data))
        for name, data, kind in extras or []:
            member = tarfile.TarInfo(name)
            if kind == "symlink":
                member.type = tarfile.SYMTYPE
                member.linkname = "../../outside"
                tar.addfile(member)
            elif kind == "hardlink":
                member.type = tarfile.LNKTYPE
                member.linkname = "bin/api"
                tar.addfile(member)
            elif kind == "directory":
                member.type = tarfile.DIRTYPE
                tar.addfile(member)
            else:
                data = data or b""
                member.size = len(data)
                tar.addfile(member, io.BytesIO(data))


def parent_dirs(name: str):
    pieces = name.split("/")[:-1]
    for end in range(1, len(pieces) + 1):
        yield "/".join(pieces[:end])


class VerifierTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="kapsora-verifier-test-")
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.archive = self.root / "kapsora-customer-test-fixture-1.tar.gz"
        self.files = payload()
        self.manifest = manifest_for(self.files)
        self.make_archive()
        baseline = self.run_verifier()
        self.assertEqual(baseline.returncode, 0, baseline.stdout + baseline.stderr)

    def make_archive(self, extras=None):
        archive(self.archive, self.files, self.manifest, extras)
        digest = hashlib.sha256(self.archive.read_bytes()).hexdigest()
        self.sidecar = Path(str(self.archive) + ".sha256")
        self.sidecar.write_text(f"{digest}  {self.archive.name}\n", encoding="ascii", newline="\n")

    def run_verifier(self, *args, stage: Path | None = None):
        command = [sys.executable, str(VERIFIER), str(self.archive), *map(str, args)]
        if stage is not None:
            command += ["--stage", str(stage)]
        return subprocess.run(command, cwd=self.root, capture_output=True, text=True, timeout=15)

    def rejects(self, *args, stage: Path | None = None):
        result = self.run_verifier(*args, stage=stage)
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_valid_archive_and_staging(self):
        self.assertEqual(self.run_verifier().returncode, 0)
        stage = self.root / "stage"
        stage.mkdir(mode=0o700)
        result = self.run_verifier(stage=stage)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        for name, data in self.files.items():
            self.assertEqual((stage / name).read_bytes(), data)
        self.assertTrue((stage / "manifest.json").is_file())

    def test_outer_hash_and_malformed_checksum_rejected(self):
        self.sidecar.write_text(f"{'f' * 64}  {self.archive.name}\n", encoding="ascii", newline="\n")
        self.rejects()
        for content in ("garbage\n", f"{'0' * 64}  wrong.tar.gz\n", ""):
            with self.subTest(content=content):
                self.sidecar.write_text(content, encoding="ascii", newline="\n")
                self.rejects()

    def test_explicit_hash_and_explicit_sidecar(self):
        digest = hashlib.sha256(self.archive.read_bytes()).hexdigest()
        explicit = self.run_verifier("--sha256", digest)
        self.assertEqual(explicit.returncode, 0, explicit.stdout + explicit.stderr)
        sidecar = self.run_verifier("--sha256-file", self.sidecar)
        self.assertEqual(sidecar.returncode, 0, sidecar.stdout + sidecar.stderr)
        self.rejects("--sha256", "0" * 64)

    def test_content_and_size_disagreement_rejected(self):
        self.files["bin/api"] = elf() + b"tampered"
        self.make_archive()  # Outer checksum remains valid.
        self.rejects()
        self.files = payload()
        self.manifest["files"][0]["bytes"] += 1
        self.make_archive()
        self.rejects()

    def test_missing_binary_and_web_app_rejected(self):
        for missing in ("bin/api", "web/provider/index.html", "web/member/assets/app.js"):
            with self.subTest(missing=missing):
                self.files = payload()
                self.manifest = manifest_for(self.files)
                del self.files[missing]
                self.manifest = manifest_for(self.files)
                self.make_archive()
                self.rejects()

    def test_unlisted_extra_and_duplicate_member_rejected(self):
        for extra in ([("web/member/assets/unlisted.js", b"extra", "file")],
                      [("bin/api", elf(), "file")]):
            with self.subTest(extra=extra[0][0]):
                self.files = payload()
                self.manifest = manifest_for(self.files)
                self.make_archive(extras=extra)
                self.rejects()

    def test_traversal_absolute_and_links_rejected(self):
        attacks = [("../outside", b"escape", "file"),
                   ("/absolute", b"escape", "file"),
                   ("web/member/assets/asset.js:stream", b"ADS", "file"),
                   ("web/member/assets/link", None, "symlink"),
                   ("web/member/assets/link", None, "hardlink")]
        for attack in attacks:
            with self.subTest(attack=attack):
                self.make_archive(extras=[attack])
                self.rejects()
        self.assertFalse((self.root / "outside").exists())

    def test_stage_must_be_empty_and_plain(self):
        stage = self.root / "stage"
        stage.mkdir()
        sentinel = stage / "keep.txt"
        sentinel.write_text("untouched", encoding="ascii")
        self.rejects(stage=stage)
        self.assertEqual(sentinel.read_text(encoding="ascii"), "untouched")
        if hasattr(os, "symlink"):
            link = self.root / "linked-stage"
            try:
                link.symlink_to(stage, target_is_directory=True)
            except OSError:
                pass  # Windows may lack symlink privilege.
            else:
                self.rejects(stage=link)
                self.assertEqual(sentinel.read_text(encoding="ascii"), "untouched")

    def test_failure_leaves_stage_and_neighbor_untouched(self):
        stage = self.root / "stage"
        stage.mkdir()
        neighbor = self.root / "outside"
        neighbor.write_text("untouched", encoding="ascii")
        self.make_archive(extras=[("../outside", b"attack", "file")])
        self.rejects(stage=stage)
        self.assertEqual(list(stage.iterdir()), [])
        self.assertEqual(neighbor.read_text(encoding="ascii"), "untouched")

    def test_manifest_schema_and_target_disagreement_rejected(self):
        for change in ({"schema": 2}, {"kind": "other"},
                       {"build": {**self.manifest["build"], "goarch": "arm64"}},
                       {"build": {**self.manifest["build"], "goos": "windows"}}):
            with self.subTest(change=change):
                self.manifest = manifest_for(payload())
                self.manifest.update(change)
                self.make_archive()
                self.rejects()

    def test_legacy_rc1_requires_explicit_opt_in_and_cannot_stage(self):
        del self.files["deploy/verify_customer_test_release.py"]
        self.manifest = manifest_for(self.files)
        self.make_archive()
        self.rejects()
        legacy = self.run_verifier("--legacy-rc1")
        self.assertEqual(legacy.returncode, 0, legacy.stdout + legacy.stderr)
        stage = self.root / "stage"
        stage.mkdir()
        self.rejects("--legacy-rc1", stage=stage)

    def test_unsafe_web_payload_names_rejected_even_when_manifest_lists_them(self):
        for name in ("web/member/assets/.env.production",
                     "web/member/assets/SECRET.ENV",
                     "web/member/assets/mockServiceWorker.js",
                     "web/member/assets/credentials.json"):
            with self.subTest(name=name):
                self.files = payload()
                self.files[name] = b"unsafe fixture"
                self.manifest = manifest_for(self.files)
                self.make_archive()
                self.rejects()


if __name__ == "__main__":
    unittest.main()
