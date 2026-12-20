"""Install pinned AmneziaWG in a copy of the isolated build.py image."""
from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
import sys

import build
import run

SECURITY = "https://security.debian.org/debian-security/"
SOURCES = {
    "module.tar.gz": (
        "https://codeload.github.com/amnezia-vpn/amneziawg-linux-kernel-module/tar.gz/63ed35de3d3f135b17e8eae0b84949e7700303be",
        "e5c598f9dcfc8815a2fcce2a3557ae46456df2bcfd894287e0871f1220fbbd89"),
    "tools.tar.gz": (
        "https://codeload.github.com/amnezia-vpn/amneziawg-tools/tar.gz/ee0f0a9aa34ff0a0da4b3433b9512781cfe02843",
        "22438f231d39ea27e4bdc69707ec3103357f3cecc9ad3eecba18a61e5b39c9b9"),
}


def prepare(work, image, expected):
    run.copy_image(image, work / "disk.qcow2", expected)
    seed = work / "seed"
    seed.mkdir()
    repo = work / "repo"
    build.download(repo, build.RELEASE, build.RELEASE_SHA256)
    build.download(repo, build.INDEX, build.INDEX_SHA256)
    # Security metadata changes regularly. APT verifies current signatures,
    # expiration and contents in the guest. Exact debs are also pinned here.
    for name in ("InRelease", "main/binary-arm64/Packages.xz"):
        path = "dists/trixie-security/" + name
        build.download(repo, path, source=SECURITY + path)
    for name, (url, digest) in SOURCES.items():
        build.download(repo, name, digest, source=url)

    def fetch(item):
        path, digest = item
        base = SECURITY if path.startswith("pool/updates/") else build.MIRROR
        build.download(repo, path, digest, source=base + path)

    packages = json.loads(Path(__file__).with_name("awg-packages.json").read_text())
    with ThreadPoolExecutor(max_workers=4) as pool:
        list(pool.map(fetch, packages.items()))
    build.boot(work, repo, seed, "awg.sh")


if __name__ == "__main__":
    sys.exit(build.main(prepare, require_awg=True))
