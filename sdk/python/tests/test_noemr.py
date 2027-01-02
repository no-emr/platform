import base64
import json
import os
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer

import noemr
from noemr import shares, webhooks

ROOT = os.path.join(os.path.dirname(__file__), "..", "..", "..")


def vector(path):
    with open(os.path.join(ROOT, path)) as f:
        return json.load(f)


class WebhookTests(unittest.TestCase):
    """The same vector the Go verifier checks (pkg/events/testdata)."""

    def setUp(self):
        self.v = vector("pkg/events/testdata/webhook-vector.json")

    def test_vector_verifies(self):
        event = webhooks.parse(self.v["secret"], self.v["header"], self.v["body"].encode(), now=self.v["timestamp"] + 60)
        self.assertEqual(event["type"], "extraction.completed")

    def test_rejects(self):
        v, at = self.v, self.v["timestamp"]
        cases = [
            (v["secret"], v["header"], v["body"] + " ", at),        # altered body
            ("whsec_other", v["header"], v["body"], at),           # another secret
            (v["secret"], v["header"], v["body"], at + 301),       # too old
            (v["secret"], "t=" + str(at), v["body"], at),          # no signature
            ("", v["header"], v["body"], at),                      # no secret
        ]
        for secret, header, body, now in cases:
            with self.assertRaises(noemr.InvalidSignature):
                webhooks.verify(secret, header, body.encode(), now=now)


try:
    import cryptography  # noqa: F401
    HAVE_CRYPTO = True
except ImportError:
    HAVE_CRYPTO = False


@unittest.skipUnless(HAVE_CRYPTO, "the shares extra is not installed")
class ShareTests(unittest.TestCase):
    """The same copy the Go reader and the browser viewer open (internal/share/testdata)."""

    def setUp(self):
        self.v = vector("internal/share/testdata/share-vector.json")
        self.sealed = base64.b64decode(self.v["sealed"])

    def test_vector_opens(self):
        copy = shares.decrypt(self.v["key"], self.v["share_id"], self.sealed)
        self.assertEqual(copy["summary"]["sections"][0]["items"][0]["raw_name"], self.v["expect_raw_name"])
        self.assertEqual(len(copy["documents"]), 1)

    def test_bound_to_share_and_key(self):
        other_id = self.v["share_id"].replace("a", "b", 1)
        with self.assertRaises(noemr.ShareError):
            shares.decrypt(self.v["key"], other_id, self.sealed)
        with self.assertRaises(noemr.ShareError):
            shares.decrypt("A" * 43, self.v["share_id"], self.sealed)
        with self.assertRaises(noemr.ShareError):
            shares.decrypt(self.v["key"], self.v["share_id"], self.sealed[:10])

    def test_links(self):
        link = shares.link("https://api.example.org/", self.v["share_id"], self.v["key"])
        self.assertEqual(shares.parse_link(link), (self.v["share_id"], self.v["key"]))
        self.assertEqual(shares.parse_link(link.replace("#", "#key=")), (self.v["share_id"], self.v["key"]))
        with self.assertRaises(noemr.ShareError):
            shares.parse_link("https://api.example.org/s/abc")


class Stub(BaseHTTPRequestHandler):
    seen = []

    def log_message(self, *args):
        pass

    def _answer(self):
        length = int(self.headers.get("Content-Length") or 0)
        body = self.rfile.read(length) if length else b""
        Stub.seen.append((self.command, self.path, dict(self.headers), body))
        if self.path.startswith("/v1/patients/p1/facts") and self.command == "POST":
            if json.loads(body)["facts"][0].get("tags") == ["NOT_A_TAG"]:
                return self._json(400, {"error": {"code": "INVALID_FACTS", "message": "unknown tag", "details": {"tags": ["NOT_A_TAG"]}}})
            return self._json(201, {"fact_ids": ["f1"], "replayed": False})
        if self.path == "/v1/me":
            return self._json(200, {"principal_id": "pr1"})
        if self.path.startswith("/v1/patients/p1/documents"):
            return self._json(202, {"source_id": "s1", "status": "pending"})
        if self.path.startswith("/v1/shares/"):
            self.send_response(200)
            self.send_header("Content-Type", "application/octet-stream")
            self.end_headers()
            self.wfile.write(b"NOEMRS01sealed")
            return
        if self.path.startswith("/v1/patients/p1/facts"):
            return self._json(200, {"facts": []})
        self.send_response(429)
        self.send_header("Retry-After", "7")
        self.end_headers()

    do_GET = do_POST = do_PUT = do_DELETE = _answer

    def _json(self, status, obj):
        data = json.dumps(obj).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


class ClientTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.server = HTTPServer(("127.0.0.1", 0), Stub)
        threading.Thread(target=cls.server.serve_forever, daemon=True).start()
        cls.client = noemr.Client("http://127.0.0.1:%d/" % cls.server.server_port, token="nmr_test")

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()

    def setUp(self):
        Stub.seen.clear()

    def test_auth_and_json(self):
        self.assertEqual(self.client.me(), "pr1")
        method, path, headers, _ = Stub.seen[0]
        self.assertEqual((method, path, headers["Authorization"]), ("GET", "/v1/me", "Bearer nmr_test"))

    def test_upload_with_idempotency(self):
        out = self.client.upload_document("p1", b"%PDF-1.7", "application/pdf", document_type="lab_pdf",
                                          client_ref="r 1", idempotency_key="lab-42")
        self.assertEqual(out["source_id"], "s1")
        method, path, headers, body = Stub.seen[0]
        self.assertEqual(path, "/v1/patients/p1/documents?document_type=lab_pdf&client_ref=r+1")
        self.assertEqual((headers["Content-Type"], headers["Idempotency-Key"], body), ("application/pdf", "lab-42", b"%PDF-1.7"))

    def test_query_lists_and_flags(self):
        self.client.get_facts("p1", fact_types=["FACT_LAB", "FACT_VITAL"], include_links=True, needs_review=False, limit=5)
        self.assertEqual(Stub.seen[0][1], "/v1/patients/p1/facts?fact_types=FACT_LAB%2CFACT_VITAL&include_links=true&limit=5")

    def test_errors(self):
        with self.assertRaises(noemr.APIError) as cm:
            self.client.record_facts("p1", [{"fact_type": "FACT_LAB", "tags": ["NOT_A_TAG"]}])
        e = cm.exception
        self.assertEqual((e.status, e.code, e.details), (400, "INVALID_FACTS", {"tags": ["NOT_A_TAG"]}))
        with self.assertRaises(noemr.APIError) as cm:
            self.client.tags()
        self.assertEqual((cm.exception.status, cm.exception.retry_after), (429, 7))

    def test_open_share_sends_no_token(self):
        self.assertEqual(self.client.open_share("sh/1", passcode="123456"), b"NOEMRS01sealed")
        method, path, headers, body = Stub.seen[0]
        self.assertEqual(path, "/v1/shares/sh%2F1/open")
        self.assertNotIn("Authorization", headers)
        self.assertEqual(json.loads(body)["passcode"], "123456")


if __name__ == "__main__":
    unittest.main()
