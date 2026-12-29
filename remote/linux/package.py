# SPDX-License-Identifier: AGPL-3.0-only
"""Assemble the local Linux Dev bundle from the two built Linux programs."""
import hashlib
from pathlib import Path
import shutil

root = Path(__file__).resolve().parents[2]
out = root / "target/remote-linux"
bundle = out / "hppet-dev-linux-amd64"
bundle.mkdir(exist_ok=True)
for name in ("hppet-remote", "hppet-dev"):
    src = out / name
    with src.open("rb") as f:
        header = f.read(20)
        if header[:6] != b"\x7fELF\x02\x01" or header[18:] != b"\x3e\x00":
            raise SystemExit(f"{name} is not a Linux x64 executable")
    shutil.copy2(src, bundle / name)
for src in ("go/resources/icon.png", "remote/linux/install-dev.sh"):
    shutil.copy2(root / src, bundle / Path(src).name)

with (bundle / "SHA256SUMS").open("w", encoding="ascii", newline="\n") as checksums:
    for name in ("hppet-dev", "hppet-remote", "icon.png", "install-dev.sh"):
        with (bundle / name).open("rb") as f:
            checksums.write(f"{hashlib.file_digest(f, 'sha256').hexdigest()}  {name}\n")
print(bundle)
