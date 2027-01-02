"""Opening share links (docs/api/SHARES.md).

A link is <api>/s/<share_id>#<key>. The key never reaches the server: it
decrypts the copy that open_share fetches. Needs the "shares" extra
(pip install "noemr[shares]").
"""

import base64
import json
import urllib.parse

from .errors import ShareError

MAGIC = b"NOEMRS01"
NONCE_SIZE = 12


def parse_link(link):
    """(share_id, key) from a share link."""
    u = urllib.parse.urlsplit(link)
    parts = [p for p in u.path.split("/") if p]
    if len(parts) < 2 or parts[-2] != "s" or not u.fragment:
        raise ShareError("not a share link")
    key = u.fragment[4:] if u.fragment.startswith("key=") else u.fragment
    return parts[-1], key


def link(base_url, share_id, key):
    """The link to give the person who opens the share."""
    return base_url.rstrip("/") + "/s/" + urllib.parse.quote(share_id, safe="") + "#" + key


def decrypt(key, share_id, sealed):
    """Decrypt an encrypted copy into its JSON: format, version, summary and
    documents (each with content as base64)."""
    try:
        from cryptography.hazmat.primitives.ciphers.aead import AESGCM
    except ImportError:  # pragma: no cover
        raise ShareError('opening shares needs the cryptography package: pip install "noemr[shares]"') from None
    try:
        k = base64.urlsafe_b64decode(key + "=" * (-len(key) % 4))
    except (ValueError, TypeError):
        raise ShareError("malformed key") from None
    if len(k) != 32 or len(sealed) < len(MAGIC) + NONCE_SIZE or not sealed.startswith(MAGIC):
        raise ShareError("not a share copy")
    nonce = sealed[len(MAGIC):len(MAGIC) + NONCE_SIZE]
    try:
        plain = AESGCM(k).decrypt(nonce, sealed[len(MAGIC) + NONCE_SIZE:], b"noemr-share/v1|" + share_id.encode())
    except Exception:
        raise ShareError("the copy does not open with this key") from None
    copy = json.loads(plain)
    if copy.get("format") != "noemr-share" or copy.get("version") != 1:
        raise ShareError("unknown share format")
    return copy
