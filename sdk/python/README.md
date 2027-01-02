# NoEMR for Python

A small client for the [NoEMR platform](https://github.com/no-emr/platform)
API. It uses only the standard library. Opening share links needs
`cryptography`.

```sh
pip install noemr              # or: pip install "noemr[shares]"
```

```python
from noemr import Client, webhooks, shares

c = Client("https://api.example.org", token=API_KEY)   # a system key or a sign-in token

p = c.resolve_patient([{"kind": "mrn", "value": "MRN-1"}])
up = c.upload_document(p["patient_id"], open("lab.pdf", "rb").read(), "application/pdf",
                       idempotency_key="lab-42")
# the outcome arrives as an extraction.completed webhook

c.record_facts(p["patient_id"], [{
    "fact_type": "FACT_LAB", "raw_name": "eGFR 41", "assertion": "present", "confidence": 1,
    "tags": ["FACT_LAB", "LAB_RENAL_FUNCTION"],
    "data": {"test_name": "eGFR", "value": 41, "unit": "mL/min/1.73m2"},
}], idempotency_key="egfr-2026-01-03")

facts = c.get_facts(p["patient_id"], fact_types=["FACT_LAB"], limit=20)
```

Errors from the API raise `noemr.APIError`, with `status`, `code`, `message`,
`details` and `retry_after`.

**Webhooks.** Verify each delivery over the raw body before you parse it:

```python
event = webhooks.parse(SECRET, request.headers["NoEMR-Signature"], request.get_data())
```

**Share links.** The key is in the link's fragment and never goes to the server:

```python
share_id, key = shares.parse_link(link)
copy = shares.decrypt(key, share_id, c.open_share(share_id, passcode="123456"))
```

Methods return the API's JSON as dicts. [docs/api/API.md](../../docs/api/API.md)
describes every route and shape. Tests: `python -m unittest discover -s tests`.
