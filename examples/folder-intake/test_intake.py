"""Runs the folder intake against a stub API: upload, idempotency key, moves."""

import json
import os
import sys
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

sys.path.insert(0, os.path.dirname(__file__))
import intake  # noqa: E402
import noemr  # noqa: E402


class Stub(BaseHTTPRequestHandler):
    seen = []

    def log_message(self, *a):
        pass

    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        Stub.seen.append((self.path, self.headers["Content-Type"], self.headers["Idempotency-Key"], body))
        if body == b"bad":
            self.send_response(400)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(json.dumps({"error": {"code": "BAD_REQUEST", "message": "empty"}}).encode())
            return
        self.send_response(202)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(b'{"source_id":"s1","status":"pending"}')


class IntakeTest(unittest.TestCase):
    def test_uploads_and_moves(self):
        server = HTTPServer(("127.0.0.1", 0), Stub)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        self.addCleanup(server.shutdown)
        client = noemr.Client("http://127.0.0.1:%d" % server.server_port, token="nmr_test")
        with tempfile.TemporaryDirectory() as d:
            inbox = Path(d)
            (inbox / "lab.hl7").write_bytes(b"MSH|^~\\&|LAB\r")
            (inbox / "broken.txt").write_bytes(b"bad")
            intake.upload_new(client, "p1", inbox)
            self.assertTrue((inbox / ".uploaded" / "lab.hl7").exists())
            self.assertTrue((inbox / ".refused" / "broken.txt").exists())
        hl7 = [s for s in Stub.seen if s[3].startswith(b"MSH")][0]
        self.assertTrue(hl7[0].startswith("/v1/patients/p1/documents?client_ref="))
        self.assertEqual(hl7[1], "x-application/hl7-v2+er7")
        self.assertTrue(hl7[2].startswith("folder-") and len(hl7[2]) == 71)


if __name__ == "__main__":
    unittest.main()
