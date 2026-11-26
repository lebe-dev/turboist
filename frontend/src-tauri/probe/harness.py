#!/usr/bin/env python3
"""Disposable HTTPS instance for desktop transport probes.

Terminates TLS (mkcert) in front of a local Turboist instance, forwards every
request unchanged so CORS and SSE behavior stay identical, and records the JSON
bodies posted by the probe page to /__probe/report.

Test harness only. It is not part of the product, does not change any server
contract, and binds to loopback.
"""

import argparse
import http.client
import json
import ssl
import sys
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

UPSTREAM = ("127.0.0.1", 8790)
REPORT_FILE = "reports.jsonl"
DROP_INBOX = False
WITHOUT_DESKTOP_SESSIONS = False
LOCK = threading.Lock()

HOP_HEADERS = {
    "connection",
    "keep-alive",
    "proxy-authenticate",
    "proxy-authorization",
    "te",
    "trailers",
    "transfer-encoding",
    "upgrade",
}


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):
        sys.stderr.write("%s %s\n" % (self.address_string(), fmt % args))

    def _cors(self):
        self.send_header("Access-Control-Allow-Origin", "*")
        self.send_header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
        self.send_header("Access-Control-Allow-Headers", "content-type")

    def do_OPTIONS(self):
        self.send_response(204)
        self._cors()
        self.send_header("Content-Length", "0")
        self.end_headers()

    def do_GET(self):
        self._route()

    def do_HEAD(self):
        self._route()

    def do_POST(self):
        self._route()

    def do_PUT(self):
        self._route()

    def do_PATCH(self):
        self._route()

    def do_DELETE(self):
        self._route()

    def _route(self):
        if self.path.startswith("/__probe/"):
            return self._probe()
        if DROP_INBOX and self.command == "POST" and self.path.startswith("/api/v1/inbox/tasks"):
            # Simulate a dropped connection so the client exercises its offline path.
            self.close_connection = True
            return
        return self._proxy()

    def _read_body(self):
        length = self.headers.get("content-length")
        if not length:
            return None
        return self.rfile.read(int(length))

    def _probe(self):
        if self.path == "/__probe/health":
            payload = b'{"ok":true}'
            self.send_response(200)
            self._cors()
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)
            return
        if self.path == "/__probe/report":
            body = self._read_body() or b""
            try:
                record = json.loads(body)
            except json.JSONDecodeError:
                record = {"unparsed": body.decode("utf-8", "replace")}
            record["_receivedAt"] = __import__("datetime").datetime.now(
                __import__("datetime").timezone.utc
            ).isoformat()
            with LOCK:
                with open(REPORT_FILE, "a", encoding="utf-8") as handle:
                    handle.write(json.dumps(record) + "\n")
            sys.stderr.write("report #%d\n" % len(record))
            self.send_response(204)
            self._cors()
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        self.send_response(404)
        self._cors()
        self.send_header("Content-Length", "0")
        self.end_headers()

    def _proxy(self):
        connection = http.client.HTTPConnection(*UPSTREAM, timeout=600)
        headers = {
            name: value
            for name, value in self.headers.items()
            if name.lower() not in HOP_HEADERS | {"host", "content-length"}
        }
        headers["Host"] = "%s:%d" % UPSTREAM
        try:
            connection.request(
                self.command, self.path, body=self._read_body(), headers=headers
            )
            response = connection.getresponse()
        except OSError as error:
            self.send_response(502)
            self.send_header("Content-Type", "text/plain")
            payload = ("upstream unavailable: %s" % error).encode()
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)
            return

        content_type = response.getheader("content-type", "")
        streaming = content_type.startswith("text/event-stream")

        self.send_response(response.status, response.reason)
        for name, value in response.getheaders():
            if name.lower() in HOP_HEADERS:
                continue
            if not streaming and name.lower() == "content-length":
                continue
            self.send_header(name, value)
        if streaming:
            self.send_header("Connection", "close")
        else:
            payload = response.read()
            if (
                WITHOUT_DESKTOP_SESSIONS
                and self.command == "GET"
                and self.path.split("?", 1)[0] == "/api/config"
                and response.status == 200
            ):
                try:
                    document = json.loads(payload)
                    document.pop("capabilities", None)
                    payload = json.dumps(document).encode()
                except (json.JSONDecodeError, AttributeError):
                    pass
            self.send_header("Content-Length", str(len(payload)))
        self.end_headers()

        if streaming:
            try:
                while True:
                    chunk = response.read1(2048)
                    if not chunk:
                        break
                    self.wfile.write(chunk)
                    self.wfile.flush()
            except OSError:
                pass
        else:
            self.wfile.write(payload)
        connection.close()


def main():
    global UPSTREAM, REPORT_FILE, WITHOUT_DESKTOP_SESSIONS, DROP_INBOX
    parser = argparse.ArgumentParser()
    parser.add_argument("--port", type=int, default=8791)
    parser.add_argument("--upstream-port", type=int, default=8790)
    parser.add_argument("--cert", required=True)
    parser.add_argument("--key", required=True)
    parser.add_argument("--report-file", required=True)
    parser.add_argument(
        "--drop-inbox",
        action="store_true",
        help="drop the connection for POST /api/v1/inbox/tasks to exercise the offline path",
    )
    parser.add_argument(
        "--without-desktop-sessions",
        action="store_true",
        help="strip capabilities from GET /api/config to emulate an old server",
    )
    arguments = parser.parse_args()

    UPSTREAM = ("127.0.0.1", arguments.upstream_port)
    REPORT_FILE = arguments.report_file
    WITHOUT_DESKTOP_SESSIONS = arguments.without_desktop_sessions
    DROP_INBOX = arguments.drop_inbox
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain(arguments.cert, arguments.key)

    server = ThreadingHTTPServer(("127.0.0.1", arguments.port), Handler)
    server.daemon_threads = True
    server.socket = context.wrap_socket(server.socket, server_side=True)
    sys.stderr.write(
        "listening on https://127.0.0.1:%d -> http://127.0.0.1:%d\n"
        % (arguments.port, arguments.upstream_port)
    )
    server.serve_forever()


if __name__ == "__main__":
    main()
