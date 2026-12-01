#!/usr/bin/env python3
"""Pack the Windows executable and runtime resources from a MyGo build."""

import fnmatch
import json
from pathlib import Path
import sys
import tempfile
import zipfile


def package(build_dir, version, arch):
    executable = build_dir / "Huncrow.exe"
    if not executable.is_file():
        raise FileNotFoundError(f"Missing MyGo executable: {executable}")

    output = build_dir / f"huncrow-{version}-windows-{arch}-portable.zip"
    artifacts = (
        "huncrow-setup-*.exe",
        "huncrow-*-windows-*.tar.gz",
        "huncrow-*-windows-*.delta",
        "huncrow-*-windows-*-portable.zip",
        "update-windows-*.json",
        "install.ps1",
        "SHA256SUMS",
    )
    with tempfile.TemporaryDirectory(prefix=".portable-", dir=build_dir.resolve().parent) as temp:
        pending = Path(temp) / output.name
        with zipfile.ZipFile(pending, "w", zipfile.ZIP_DEFLATED) as archive:
            for path in sorted(build_dir.rglob("*")):
                relative = path.relative_to(build_dir)
                if len(relative.parts) == 1 and any(
                    fnmatch.fnmatchcase(path.name, pattern) for pattern in artifacts
                ):
                    continue
                if path.is_symlink():
                    raise ValueError(f"Unsupported symlink in MyGo output: {relative}")
                archive.write(path, relative.as_posix())
        pending.replace(output)
    return output


if __name__ == "__main__":
    if len(sys.argv) != 3 or sys.argv[2] not in ("amd64", "arm64"):
        sys.exit("usage: windows-portable.py <windows-build-dir> <amd64|arm64>")
    config = json.loads(Path("mygo.json").read_text(encoding="utf-8"))
    print(package(Path(sys.argv[1]), config["version"], sys.argv[2]))
