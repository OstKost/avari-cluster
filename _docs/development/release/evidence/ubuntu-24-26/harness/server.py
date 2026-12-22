#!/usr/bin/env python3
from http.server import ThreadingHTTPServer, BaseHTTPRequestHandler
import os, urllib.parse
BASE = "/private/tmp/avari-ubuntu"
class H(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    def log_message(self, fmt, *args):
        with open(BASE + "/evidence/server.log", "a") as f:
            f.write("%s %s\n" % (self.address_string(), fmt % args))
    def do_GET(self):
        p = urllib.parse.urlparse(self.path).path
        if p == "/health":
            b = b"ok\n"
            self.send_response(200); self.send_header("Content-Length", str(len(b))); self.end_headers(); self.wfile.write(b); return
        if p.startswith("/assets/"):
            name = os.path.basename(p)
            path = os.path.join(BASE, "assets", name)
            if os.path.isfile(path):
                self.send_response(200)
                self.send_header("Content-Length", str(os.path.getsize(path)))
                self.end_headers()
                with open(path, "rb") as f:
                    while True:
                        c = f.read(1 << 20)
                        if not c: break
                        self.wfile.write(c)
            else:
                self.send_error(404)
            return
        self.send_error(404)
    def do_POST(self):
        p = urllib.parse.urlparse(self.path).path
        if not p.startswith("/upload/"):
            self.send_error(404); return
        parts = p[len("/upload/"):].split("/", 1)
        if len(parts) != 2 or any(not x or not all(ch.isalnum() or ch in "-_." for ch in x) or ".." in x for x in parts):
            self.send_error(400); return
        runid, name = parts
        d = os.path.join(BASE, "evidence", runid)
        os.makedirs(d, exist_ok=True)
        n = int(self.headers.get("Content-Length", "0"))
        if n > (50 << 20):
            self.send_error(413); return
        data = self.rfile.read(n)
        with open(os.path.join(d, name), "wb") as f:
            f.write(data)
        with open(BASE + "/evidence/server.log", "a") as f:
            f.write("UPLOAD %s/%s %d\n" % (runid, name, n))
        b = b"ok\n"
        self.send_response(200); self.send_header("Content-Length", str(len(b))); self.end_headers(); self.wfile.write(b)
if __name__ == "__main__":
    os.makedirs(BASE + "/evidence", exist_ok=True)
    ThreadingHTTPServer(("127.0.0.1", 18080), H).serve_forever()
