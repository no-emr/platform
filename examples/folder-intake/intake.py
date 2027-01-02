"""Folder intake: upload each new file in a folder to one NoEMR record.

    python intake.py ./inbox

Settings: NOEMR_API_URL, NOEMR_API_KEY (ingest scope), NOEMR_PATIENT_ID,
and optionally NOEMR_WEBHOOK_SECRET and NOEMR_WEBHOOK_PORT (default 8099).
"""

import hashlib
import mimetypes
import os
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

import noemr
from noemr import webhooks

POLL_SECONDS = 2
MIME_BY_SUFFIX = {
    ".hl7": "x-application/hl7-v2+er7",
    ".json": "application/fhir+json",
    ".txt": "text/plain",
    ".m4a": "audio/mp4",
    ".ogg": "audio/ogg",
    ".opus": "audio/ogg",
}


def log(msg):
    print(time.strftime("%H:%M:%S"), msg, flush=True)


def mime_of(path):
    return MIME_BY_SUFFIX.get(path.suffix.lower()) or mimetypes.guess_type(path.name)[0] or "application/octet-stream"


def settled(path):
    """A file still being written is skipped until its size stops changing."""
    size = path.stat().st_size
    time.sleep(0.3)
    return size > 0 and path.stat().st_size == size


def upload_new(client, patient_id, inbox):
    done, refused = inbox / ".uploaded", inbox / ".refused"
    done.mkdir(exist_ok=True)
    refused.mkdir(exist_ok=True)
    for path in sorted(p for p in inbox.iterdir() if p.is_file() and not p.name.startswith(".")):
        if not settled(path):
            continue
        data = path.read_bytes()
        digest = hashlib.sha256(data).hexdigest()
        try:
            out = client.upload_document(patient_id, data, mime_of(path), idempotency_key="folder-" + digest,
                                         client_ref=digest[:16])
        except noemr.APIError as e:
            if e.status >= 500 or e.status == 429:
                log(f"API unavailable ({e.status}); will retry")
                return
            log(f"refused {path.name}: {e.status} {e.code}")
            path.rename(refused / path.name)
            continue
        except OSError as e:
            log(f"API unreachable ({e}); will retry")
            return
        log(f"uploaded {path.name} as {out['source_id']} ({out.get('status', '')})")
        path.rename(done / path.name)


def webhook_server(secret, port):
    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def do_POST(self):
            body = self.rfile.read(min(int(self.headers.get("Content-Length") or 0), 1 << 20))
            try:
                event = webhooks.parse(secret, self.headers.get(webhooks.SIGNATURE_HEADER), body)
            except (noemr.InvalidSignature, ValueError):
                self.send_response(401)
                self.end_headers()
                return
            self.send_response(204)
            self.end_headers()
            # IDs, status and counts only: no clinical content in logs
            if event.get("type") == "extraction.completed":
                log(f"processed {event.get('source_id')}: {event.get('status')}, "
                    f"{event.get('facts_stored', 0)} facts, {event.get('facts_needs_review', 0)} to review")
            else:
                log(f"event {event.get('type')} {event.get('event_id')}")

    server = HTTPServer(("127.0.0.1", port), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    log(f"webhooks on http://127.0.0.1:{port}/")


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    inbox = Path(sys.argv[1])
    inbox.mkdir(parents=True, exist_ok=True)
    client = noemr.Client(os.environ["NOEMR_API_URL"], token=os.environ["NOEMR_API_KEY"])
    patient_id = os.environ["NOEMR_PATIENT_ID"]
    if os.environ.get("NOEMR_WEBHOOK_SECRET"):
        webhook_server(os.environ["NOEMR_WEBHOOK_SECRET"], int(os.environ.get("NOEMR_WEBHOOK_PORT", "8099")))
    log(f"watching {inbox.resolve()}")
    while True:
        upload_new(client, patient_id, inbox)
        time.sleep(POLL_SECONDS)


if __name__ == "__main__":
    main()
