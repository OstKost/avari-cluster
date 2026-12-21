#!/usr/bin/env python3
"""Release preflight: validates repo-side prerequisites and prints owner actions."""
import argparse
import json
import os
import re
import sys
from pathlib import Path

VERSION_RE = re.compile(r"^[0-9]+\.[0-9]+\.[0-9]+([.-][A-Za-z0-9]+)*$")
DEFAULT_COMPAT = Path(__file__).resolve().parents[2] / "packaging" / "release" / "compat.json"

OWNER_ACTIONS = [
    "Secret `AVARI_RELEASE_SIGNING_KEY` is configured in GitHub Environment `release` (Ed25519 PKCS#8 private key PEM, 0600 locally, never committed).",
    "GitHub Environment `release` has required reviewers enabled.",
    "Public key is installed on every server at `/etc/avari-cluster-updater/release-public-key.pem`.",
    "Server has release scripts, `compat.json`, systemd units, `config.json` and the backup hook; `avari-cluster-updater.timer` is enabled.",
    "For a private release repository, `auth_token_file` (0600, read-only release permission) is installed on the server; otherwise publish through a public mirror.",
    "After publication: verify `release-manifest.json` and `.sig`, run `avari-cluster-updater check`, apply on a canary server and check smoke/health before the fleet.",
]


def write_summary(path, version, channel, ok, detail=""):
    if not path:
        return
    lines = [
        f"## Release preflight `v{version}` ({channel})",
        "",
        f"- Status: **{'OK' if ok else 'FAILED'}**",
    ]
    if detail:
        lines.append(f"- Detail: {detail}")
    lines += [
        "- CI/CD does automatically: build `linux/amd64` and `linux/arm64` bundles, `SHA256SUMS`, signed `release-manifest.json`, GitHub Release, and this checklist.",
        "",
        "### Owner actions (manual)",
    ]
    lines += [f"- [ ] {item}" for item in OWNER_ACTIONS]
    with open(path, "a", encoding="utf-8") as f:
        f.write("\n".join(lines) + "\n")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--version", required=True, help="release version without leading v")
    parser.add_argument("--channel", default="", help="stable or rc; derived from version when omitted")
    parser.add_argument("--compat-file", default=str(DEFAULT_COMPAT), help="compatibility matrix path")
    parser.add_argument("--summary", default="", help="append owner checklist to this markdown file")
    parser.add_argument("--require-signing-key", action="store_true", help="require AVARI_RELEASE_SIGNING_KEY in environment")
    args = parser.parse_args()

    version = args.version.strip()
    channel = args.channel.strip()
    summary_path = args.summary
    detail = ""

    def fail(message):
        nonlocal detail
        detail = message
        write_summary(summary_path, version or "?", channel or "?", False, message)
        print(f"PREFLIGHT FAIL: {message}", file=sys.stderr)
        return 1

    if not VERSION_RE.match(version):
        return fail(f"invalid release version {version!r}")
    if not channel:
        channel = "rc" if "-" in version else "stable"
    if channel not in ("stable", "rc"):
        return fail(f"invalid channel {channel!r}; expected stable or rc")
    expected_channel = "rc" if "-" in version else "stable"
    if channel != expected_channel:
        return fail(
            f"version {version} requires channel {expected_channel}, got {channel}"
        )

    compat_path = Path(args.compat_file)
    try:
        compat = json.loads(compat_path.read_text(encoding="utf-8"))
    except Exception as exc:
        return fail(f"cannot read compatibility matrix {compat_path}: {exc}")
    if compat.get("schema") != 1:
        return fail(f"unsupported compat schema in {compat_path}")
    if compat.get("release") != version:
        return fail(
            f"{compat_path} has release={compat.get('release')!r}, expected {version!r}; "
            "update backend/packaging/release/compat.json (release and verified accepted_pairs) before tagging"
        )
    pairs = compat.get("accepted_pairs", [])
    matching = [
        p for p in pairs
        if isinstance(p, dict)
        and p.get("to") == version
        and p.get("upgrade") in ("verified", "verified-synthetic")
    ]
    if not matching:
        return fail(
            f"{compat_path} has no verified/verified-synthetic accepted_pair with to={version!r}; "
            "add the verified upgrade pair and evidence before tagging"
        )
    if args.require_signing_key and not os.environ.get("AVARI_RELEASE_SIGNING_KEY", "").strip():
        return fail(
            "AVARI_RELEASE_SIGNING_KEY is not set; add the Ed25519 private key PEM "
            "to GitHub Environment `release` secret before publishing"
        )

    write_summary(summary_path, version, channel, True)
    print(f"PREFLIGHT OK version={version} channel={channel} matching_pairs={len(matching)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
