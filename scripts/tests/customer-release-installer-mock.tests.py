"""Fixture-only Git Bash control-flow checks for deploy/install.sh.

This copies the installer to a temporary tree and asserts exact substitutions for
its fixed Linux destinations. Fake commands log privileged operations; no real
Linux account, service, or /opt or /etc path is touched. This is a shell-flow
mock, not Linux/systemd acceptance testing.
"""

from __future__ import annotations

import os
from pathlib import Path
import runpy
import shlex
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[2]
INSTALLER = ROOT / "deploy" / "install.sh"
FIXTURE = runpy.run_path(str(Path(__file__).with_name("customer-release-verifier.tests.py")))


def bash_path(path: Path) -> str:
    path = path.resolve()
    drive = path.drive.rstrip(":").lower()
    return "/" + drive + path.as_posix()[2:] if drive else path.as_posix()


def write_executable(path: Path, body: str):
    path.write_text("#!/usr/bin/env bash\nset -euo pipefail\n" + body, encoding="utf-8", newline="\n")
    path.chmod(0o755)


class InstallerMockTests(unittest.TestCase):
    def setUp(self):
        self.bash = Path(r"C:\Program Files\Git\bin\bash.exe")
        if not self.bash.is_file():
            self.skipTest("Git Bash is unavailable")
        self.temporary = tempfile.TemporaryDirectory(prefix="kapsora-installer-mock-")
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.root_bash = bash_path(self.root)
        self.sandbox = self.root / "fixture-root"
        self.sandbox.mkdir()
        self.stubs = self.root / "stubs"
        self.stubs.mkdir()
        self.log = self.root / "commands.log"
        self.log.write_text("", encoding="utf-8")
        self.archive = self.root / "fixture.tar.gz"
        files = FIXTURE["payload"]()
        FIXTURE["archive"](self.archive, files)
        self.install_script = self.root / "install.sh"
        script = INSTALLER.read_text(encoding="utf-8-sig")
        replacements = {
            "PREFIX=/opt/kapsora": f"PREFIX={self.root_bash}/fixture-root/opt/kapsora",
            "ETC=/etc/kapsora": f"ETC={self.root_bash}/fixture-root/etc/kapsora",
            "STATE=/var/lib/kapsora": f"STATE={self.root_bash}/fixture-root/var/lib/kapsora",
            "/etc/systemd/system": f"{self.root_bash}/fixture-root/etc/systemd/system",
            "for path in /opt /etc /var /var/lib /etc/systemd":
                f"for path in {self.root_bash}/fixture-root/opt {self.root_bash}/fixture-root/etc "
                f"{self.root_bash}/fixture-root/var {self.root_bash}/fixture-root/var/lib "
                f"{self.root_bash}/fixture-root/etc/systemd",
        }
        for old, new in replacements.items():
            self.assertIn(old, script, f"Installer destination contract changed: {old}")
            script = script.replace(old, new)
        # The fixture copy invokes a command stub whose sole job is to extract
        # fixture bytes into stage or simulate a preflight rejection.
        self.install_script.write_text(script, encoding="utf-8", newline="\n")
        self.install_script.chmod(0o755)
        self.make_stubs()
        etc = self.sandbox / "etc" / "kapsora"
        etc.mkdir(parents=True)
        (self.sandbox / "etc" / "systemd" / "system").mkdir(parents=True)
        (etc / "api.env").write_text("READY=true\n", encoding="ascii")
        (etc / "migrate.env").write_text("READY=true\n", encoding="ascii")

    def make_stubs(self):
        write_executable(self.stubs / "id", """\
if [[ "${1:-}" == -u ]]; then echo 0; exit 0; fi
exit 1
""")
        write_executable(self.stubs / "python3", """\
echo "verify $*" >> "$MOCK_LOG"
[[ "${MOCK_VERIFY_FAIL:-0}" == 0 ]] || exit 42
archive=$2; shift 2
[[ "${1:-}" == --stage ]] || exit 43
stage=$2
tar -xzf "$archive" -C "$stage"
""")
        write_executable(self.stubs / "install", """\
echo "install $*" >> "$MOCK_LOG"
directory=0; args=()
while (($#)); do
  case "$1" in
    -d) directory=1; shift ;;
    -m|-o|-g) shift 2 ;;
    *) args+=("$1"); shift ;;
  esac
done
if ((directory)); then mkdir -p "${args[@]}"; else cp "${args[0]}" "${args[1]}"; fi
""")
        write_executable(self.stubs / "systemctl", """\
echo "systemctl $*" >> "$MOCK_LOG"
if [[ "${1:-}" == show ]]; then echo loaded; fi
if [[ "${1:-}" == stop && "${MOCK_STOP_FAIL:-0}" == 1 ]]; then exit 54; fi
""")
        write_executable(self.stubs / "mv", """\
echo "mv $*" >> "$MOCK_LOG"
/usr/bin/mv "$@"
""")
        for command in ("systemd-analyze", "curl", "sleep", "useradd", "chmod", "chown"):
            write_executable(self.stubs / command, f'echo "{command} $*" >> "$MOCK_LOG"\n')

    def invoke(self, *args: str, fail_preflight=False, fail_stop=False):
        env = os.environ.copy()
        env["MOCK_LOG"] = bash_path(self.log)
        env["MOCK_VERIFY_FAIL"] = "1" if fail_preflight else "0"
        env["MOCK_STOP_FAIL"] = "1" if fail_stop else "0"
        command = (
            f"PATH={shlex.quote(bash_path(self.stubs))}:$PATH "
            f"{shlex.quote(bash_path(self.install_script))} "
            f"{shlex.quote(bash_path(self.archive))} "
            + " ".join(shlex.quote(arg) for arg in args)
        )
        return subprocess.run([str(self.bash), "-lc", command], env=env,
                              capture_output=True, text=True, timeout=30)

    def events(self):
        return self.log.read_text(encoding="utf-8").splitlines()

    def test_rejected_preflight_leaves_destinations_untouched(self):
        sentinel = self.sandbox / "etc" / "kapsora" / "api.env"
        before = sentinel.read_bytes()
        result = self.invoke(fail_preflight=True)
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(len(self.events()), 1)
        self.assertTrue(self.events()[0].startswith("verify "))
        self.assertEqual(sentinel.read_bytes(), before)
        self.assertFalse((self.sandbox / "opt").exists())
        self.assertEqual(list((self.sandbox / "etc" / "systemd" / "system").iterdir()), [])

    def test_staged_units_and_stop_install_migrate_start_order(self):
        result = self.invoke()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        events = self.events()
        def index(prefix):
            return next(i for i, event in enumerate(events) if event.startswith(prefix))
        self.assertLess(index("verify "), index("install "))
        self.assertLess(index("systemctl stop "), index("systemctl start kapsora-migrate"))
        self.assertLess(index("systemctl start kapsora-migrate"), index("systemctl enable --now"))
        self.assertLess(index("install -m 0755"), index("systemctl stop "))
        self.assertLess(index("systemctl stop "), index("mv -f"))
        for unit in ("api", "worker", "scheduler", "migrate"):
            installed = self.sandbox / "etc" / "systemd" / "system" / f"kapsora-{unit}.service"
            self.assertEqual(installed.read_bytes(), b"fixture deploy asset\n")

    def test_no_restart_skips_service_commands(self):
        result = self.invoke("--no-restart")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertFalse(any(event.startswith(("systemctl ", "systemd-analyze "))
                             for event in self.events()))

    def test_failed_service_stop_preserves_installed_release(self):
        existing = {
            "opt/kapsora/bin/api": b"old binary",
            "opt/kapsora/web/member/index.html": b"old web",
            "etc/systemd/system/kapsora-api.service": b"old unit",
        }
        for name, data in existing.items():
            target = self.sandbox / name
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(data)
        result = self.invoke(fail_stop=True)
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertTrue(any(event.startswith("systemctl stop ") for event in self.events()))
        self.assertFalse(any(event.startswith("mv ") for event in self.events()))
        for name, data in existing.items():
            self.assertEqual((self.sandbox / name).read_bytes(), data)


if __name__ == "__main__":
    unittest.main()
