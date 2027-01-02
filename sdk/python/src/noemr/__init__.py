"""Python client for the NoEMR platform.

    from noemr import Client
    c = Client("https://api.example.org", token=API_KEY)
    p = c.resolve_patient([{"kind": "mrn", "value": "MRN-1"}])
    c.upload_document(p["patient_id"], open("lab.pdf", "rb").read(), "application/pdf",
                      idempotency_key="lab-42")

Webhook deliveries: noemr.webhooks.verify. Share links: noemr.shares.
"""

from .client import Client
from .errors import APIError, InvalidSignature, NoEMRError, ShareError
from . import shares, webhooks

__all__ = ["Client", "APIError", "InvalidSignature", "NoEMRError", "ShareError", "shares", "webhooks"]
__version__ = "0.2.0"
