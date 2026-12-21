#!/usr/bin/env python3
"""Synthetic smoke for the launch admin API. Never prints credentials."""
import argparse
import json
import sys
import time
import urllib.error
import urllib.parse
import urllib.request


def call(base, method, path, token=None, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(base.rstrip("/") + path, data=data, method=method)
    if body is not None:
        req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", "Bearer " + token)
    try:
        with urllib.request.urlopen(req, timeout=20) as resp:
            raw = resp.read()
            return resp.status, json.loads(raw) if raw.strip() else None
    except urllib.error.HTTPError as exc:
        raw = exc.read()
        try:
            payload = json.loads(raw)
        except Exception:
            payload = {"error": "invalid response"}
        return exc.code, payload


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--url", required=True, help="admin API base URL")
    parser.add_argument("--password-file", required=True, help="admin password file")
    parser.add_argument("--user", default="", help="test user name; generated if empty")
    parser.add_argument("--node", default="", help="target node ID for user operations (default entry)")
    args = parser.parse_args()
    base = args.url.rstrip("/")
    suffix = "?node=" + urllib.parse.quote(args.node, safe="") if args.node else ""
    with open(args.password_file, "rb") as fh:
        password = fh.read().decode().strip()
    status, login = call(base, "POST", "/api/v1/auth/login", body={"password": password})
    if status != 200 or not login or not login.get("token"):
        print("login failed", status, file=sys.stderr)
        return 1
    token = login["token"]
    status, nodes = call(base, "GET", "/api/v1/nodes", token)
    if status != 200:
        print("nodes failed", status, file=sys.stderr)
        return 1
    node_list = nodes.get("nodes", [])
    online = [n for n in node_list if n.get("online")]
    print(json.dumps({"nodes": len(node_list), "online": len(online), "protocols": {n["id"]: n.get("protocols", []) for n in node_list}}, ensure_ascii=False))
    if not node_list or len(online) != len(node_list):
        print("not all nodes are online", file=sys.stderr)
        return 1
    user = args.user or f"smoke-{int(time.time())}"
    status, created = call(base, "POST", "/api/v1/users" + suffix, token, {"name": user})
    if status != 201:
        print("create user failed", status, created, file=sys.stderr)
        return 1
    try:
        status, listed = call(base, "GET", "/api/v1/users" + suffix, token)
        if status != 200 or not any(u.get("name") == user for u in listed.get("users", [])):
            print("user list check failed", status, file=sys.stderr)
            return 1
        status, reset = call(base, "POST", f"/api/v1/users/{user}/password" + suffix, token, {})
        if status != 200 or not reset or not reset.get("updated"):
            print("password reset failed", status, reset, file=sys.stderr)
            return 1
        status, bundle = call(base, "POST", f"/api/v1/users/{user}/profiles/export" + suffix, token, {})
        if status != 200 or not bundle.get("profiles"):
            print("profile export failed", status, file=sys.stderr)
            return 1
        protocols = [p.get("id", "") for p in bundle.get("profiles", [])]
        print(json.dumps({"user": user, "created_protocols": created.get("protocols", []), "exported_profiles": protocols, "warnings": listed.get("warnings", [])}, ensure_ascii=False))
        status, deleted = call(base, "DELETE", f"/api/v1/users/{user}" + suffix, token)
        if status != 200:
            print("revoke failed", status, deleted, file=sys.stderr)
            return 1
        print(json.dumps({"revoked": deleted.get("deleted", []), "missing": deleted.get("missing", [])}, ensure_ascii=False))
    finally:
        # Best-effort cleanup; idempotent delete.
        call(base, "DELETE", f"/api/v1/users/{user}" + suffix, token)
    call(base, "POST", "/api/v1/auth/logout", token)
    return 0


if __name__ == "__main__":
    sys.exit(main())
