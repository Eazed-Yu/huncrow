#!/usr/bin/env python3
"""Check portable ZIP contents and release download assets."""

import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
import zipfile


HERE = Path(__file__).resolve().parent


class WindowsPortableTest(unittest.TestCase):
    def build_zip(self, work, version, arch, *, check=True):
        (work / "mygo.json").write_text(json.dumps({"version": version}), encoding="utf-8")
        return subprocess.run(
            [sys.executable, HERE / "windows-portable.py", f"build/windows-{arch}", arch],
            cwd=work, capture_output=True, encoding="utf-8", check=check,
        )

    def test_stable_and_beta_zip_contains_the_app_and_resources(self):
        for version, arch in (("2.3.4", "amd64"), ("2.3.4-beta-20260203040506", "arm64")):
            with self.subTest(version=version, arch=arch), tempfile.TemporaryDirectory() as temp:
                work = Path(temp)
                build = work / "build" / f"windows-{arch}"
                output = f"huncrow-{version}-windows-{arch}-portable.zip"
                files = {
                    "Huncrow.exe": b"executable",
                    "runtime.dll": b"runtime",
                    ".mygo-files": b"Huncrow.exe\nruntime.dll\nresources\n",
                    "resources/.hidden": b"hidden resource",
                    "resources/install.ps1": b"nested resource",
                }
                for name, content in files.items():
                    path = build / name
                    path.parent.mkdir(parents=True, exist_ok=True)
                    path.write_bytes(content)
                (build / "empty").mkdir()
                for name in (
                    f"huncrow-setup-{version}-{arch}.exe",
                    f"huncrow-{version}-windows-{arch}.tar.gz",
                    f"huncrow-2.3.3-to-{version}-windows-{arch}.delta",
                    f"huncrow-2.3.3-windows-{arch}-portable.zip",
                    f"update-windows-{arch}.json",
                    "install.ps1",
                    "SHA256SUMS",
                    output,
                ):
                    (build / name).write_bytes(b"excluded build artifact")

                result = self.build_zip(work, version, arch)
                self.assertEqual(work / Path(result.stdout.strip()), build / output)
                with zipfile.ZipFile(build / output) as archive:
                    self.assertIsNone(archive.testzip())
                    self.assertEqual(len(archive.namelist()), len(files) + 2)
                    self.assertEqual(set(archive.namelist()), {*files, "empty/", "resources/"})
                    for name, content in files.items():
                        self.assertEqual(archive.read(name), content)

    def test_missing_executable_fails(self):
        with tempfile.TemporaryDirectory() as temp:
            work = Path(temp)
            build = work / "build" / "windows-amd64"
            build.mkdir(parents=True)
            result = self.build_zip(work, "2.3.4", "amd64", check=False)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("Missing MyGo executable", result.stderr)
            self.assertEqual(list(build.iterdir()), [])


class DownloadNotesTest(unittest.TestCase):
    def test_download_table_requires_every_asset_exactly_once(self):
        # Use the full Git Bash path on Windows to avoid launching WSL.
        bash = shutil.which("bash")
        self.assertIsNotNone(bash, "Bash executable not found in PATH")
        assets = {
            "huncrow-2.3.4-arm64.dmg": "DMG",
            "huncrow-2.3.4-amd64.dmg": "DMG",
            "huncrow-setup-2.3.4-amd64.exe": "Installer",
            "huncrow-2.3.4-windows-amd64-portable.zip": "Portable ZIP",
            "huncrow-setup-2.3.4-arm64.exe": "Installer",
            "huncrow-2.3.4-windows-arm64-portable.zip": "Portable ZIP",
            "huncrow_2.3.4_amd64.deb": ".deb",
            "huncrow-2.3.4-1.x86_64.rpm": ".rpm",
            "huncrow-2.3.4-linux-amd64.tar.gz": ".tar.gz",
            "huncrow_2.3.4_arm64.deb": ".deb",
            "huncrow-2.3.4-1.aarch64.rpm": ".rpm",
            "huncrow-2.3.4-linux-arm64.tar.gz": ".tar.gz",
            "install.sh": "install.sh",
            "SHA256SUMS": "SHA256SUMS",
        }
        with tempfile.TemporaryDirectory() as temp:
            dist = Path(temp)
            command = [bash, (HERE / "release-download-notes.sh").as_posix(),
                       dist.as_posix(), "v2.3.4", "example/huncrow"]
            for name in assets:
                (dist / name).touch()
            result = subprocess.run(command, capture_output=True, encoding="utf-8", check=True)
            base = "https://github.com/example/huncrow/releases/download/v2.3.4"
            for name, label in assets.items():
                with self.subTest(asset=name):
                    self.assertIn(f"[{label}]({base}/{name})", result.stdout)
                    (dist / name).unlink()
                    missing = subprocess.run(command, capture_output=True, encoding="utf-8")
                    self.assert_asset_failure(missing, 0)
                    (dist / name).touch()

            for name in ("huncrow-2.3.5-1.aarch64.rpm", "huncrow-2.3.5-windows-amd64-portable.zip"):
                with self.subTest(duplicate=name):
                    (dist / name).touch()
                    duplicate = subprocess.run(command, capture_output=True, encoding="utf-8")
                    self.assert_asset_failure(duplicate, 2)
                    (dist / name).unlink()

    def assert_asset_failure(self, result, count):
        self.assertNotEqual(result.returncode, 0)
        self.assertRegex(result.stderr, rf"expected one asset matching .+, found {count}")
        self.assertEqual(result.stdout, "")


if __name__ == "__main__":
    unittest.main()
