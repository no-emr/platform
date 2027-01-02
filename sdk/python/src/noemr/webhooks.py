"""Verifying webhook deliveries (docs/api/API.md, Webhooks)."""

import hashlib
import hmac
import json
import time

from .errors import InvalidSignature

SIGNATURE_HEADER = "NoEMR-Signature"
DEFAULT_TOLERANCE = 300  # seconds


def verify(secret, header, body, now=None, tolerance=DEFAULT_TOLERANCE):
    """Check a delivery's NoEMR-Signature over the raw body, exactly as
    received, before parsing it. Raises InvalidSignature."""
    if not secret:
        raise InvalidSignature("no secret configured")
    if isinstance(body, str):
        body = body.encode()
    ts, sigs = None, []
    for part in (header or "").split(","):
        name, _, value = part.strip().partition("=")
        if name == "t":
            ts = value
        elif name == "v1":
            try:
                sigs.append(bytes.fromhex(value))
            except ValueError:
                pass
    if not ts or not sigs:
        raise InvalidSignature("malformed signature header")
    try:
        at = int(ts)
    except ValueError:
        raise InvalidSignature("malformed timestamp") from None
    now = time.time() if now is None else now
    if abs(now - at) > tolerance:
        raise InvalidSignature("timestamp outside tolerance")
    expected = hmac.new(secret.encode(), ts.encode() + b"." + body, hashlib.sha256).digest()
    if not any(hmac.compare_digest(expected, s) for s in sigs):
        raise InvalidSignature("signature mismatch")


def parse(secret, header, body, now=None, tolerance=DEFAULT_TOLERANCE):
    """verify, then decode the event."""
    verify(secret, header, body, now, tolerance)
    return json.loads(body)
