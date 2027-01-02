"""The NoEMR API client. Standard library only."""

import json
import urllib.error
import urllib.parse
import urllib.request

from .errors import APIError

_ROUTE_IDS = 3  # path segments kept in error messages: /v1/patients, not the IDs


class Client:
    """A client for one NoEMR API.

    token is a system key (nmr_...) or a person's or app's sign-in token; it
    is sent as a bearer token. Methods return the API's JSON as dicts and
    lists; see docs/api/API.md for each shape.
    """

    def __init__(self, base_url, token=None, timeout=30.0, user_agent="noemr-python/0.2.0"):
        self.base_url = base_url.rstrip("/")
        self.token = token
        self.timeout = timeout
        self.user_agent = user_agent

    def with_token(self, token):
        """A client for the same API with another token."""
        return Client(self.base_url, token, self.timeout, self.user_agent)

    # -- transport -------------------------------------------------------

    def request(self, method, path, body=None, content_type=None, headers=None, query=None, raw=False, auth=True):
        """Send one request. body is bytes, or an object sent as JSON."""
        url = self.base_url + path
        q = _query(query)
        if q:
            url += "?" + q
        h = {"User-Agent": self.user_agent, "Accept": "application/json"}
        if auth and self.token:
            h["Authorization"] = "Bearer " + self.token
        data = None
        if body is not None:
            if isinstance(body, (bytes, bytearray, memoryview)):
                data = bytes(body)
            else:
                data = json.dumps(body).encode()
                content_type = content_type or "application/json"
        if content_type:
            h["Content-Type"] = content_type
        h.update(headers or {})
        req = urllib.request.Request(url, data=data, method=method, headers=h)
        try:
            with urllib.request.urlopen(req, timeout=self.timeout) as resp:
                payload = resp.read()
        except urllib.error.HTTPError as e:
            raise _api_error(e, method, path) from None
        if raw:
            return payload
        if not payload:
            return None
        return json.loads(payload)

    def _get(self, path, **query):
        return self.request("GET", path, query=query)

    def _post(self, path, body=None, **kw):
        return self.request("POST", path, body=body if body is not None else {}, **kw)

    # -- identity and records ---------------------------------------------

    def me(self):
        """The signed-in principal's ID: an owner grants access to it."""
        return self._get("/v1/me")["principal_id"]

    def organization(self):
        return self._get("/v1/organization")

    def start_record(self, role="owner", **fields):
        """Start a personal record (role owner) or one for someone else (custodian)."""
        return self._post("/v1/patients", dict(fields, role=role))

    def resolve_patient(self, identifiers, date_of_birth=None, sex=None):
        """Find or create a patient by identifiers (system key):
        [{"kind": "mrn" | "phone" | "email" | "external", "value": ...}]."""
        if isinstance(identifiers, dict):
            identifiers = [identifiers]
        body = {"identifiers": list(identifiers)}
        if date_of_birth:
            body["date_of_birth"] = date_of_birth
        if sex:
            body["sex"] = sex
        return self._post("/v1/patients", body)

    def list_patients(self, limit=None, offset=None):
        return self._get("/v1/patients", limit=limit, offset=offset)

    # -- documents -------------------------------------------------------

    def upload_document(self, patient_id, data, mime_type, document_type=None, note=None, client_ref=None,
                        idempotency_key=None, sender=None):
        """Upload a photo, PDF, audio, FHIR bundle, HL7 v2 message or text. The
        outcome arrives later as an extraction.completed event."""
        headers = {"Idempotency-Key": idempotency_key} if idempotency_key else None
        return self.request("POST", _patient(patient_id, "documents"), body=bytes(data), content_type=mime_type,
                            headers=headers, query={"document_type": document_type, "note": note,
                                                    "client_ref": client_ref, "sender": sender})

    def get_document(self, patient_id, source_id):
        return self._get(_patient(patient_id, "documents/" + _seg(source_id)))

    def list_documents(self, patient_id, limit=None, offset=None):
        return self._get(_patient(patient_id, "documents"), limit=limit, offset=offset)

    def download_document(self, patient_id, source_id):
        """The original as uploaded, as bytes."""
        return self.request("GET", _patient(patient_id, "documents/" + _seg(source_id) + "/content"), raw=True)

    def remove_document(self, patient_id, source_id):
        """Remove a document and every fact read from it (owner or custodian)."""
        return self.request("DELETE", _patient(patient_id, "documents/" + _seg(source_id)))

    # -- facts -----------------------------------------------------------

    def record_facts(self, patient_id, facts, label=None, idempotency_key=None):
        """Store structured facts. An unknown tag or a failed rule refuses the
        whole write with APIError code INVALID_FACTS."""
        body = {"facts": list(facts)}
        if label:
            body["label"] = label
        headers = {"Idempotency-Key": idempotency_key} if idempotency_key else None
        return self.request("POST", _patient(patient_id, "facts"), body=body, headers=headers)

    def get_facts(self, patient_id, **query):
        """Query facts: fact_types, tags_any, tags_all, tags_exclude, assertions
        (lists), start_date, end_date, order_by, min_confidence, include_negated,
        include_superseded, needs_review, include_links, limit, offset."""
        return self._get(_patient(patient_id, "facts"), **query)

    def related_facts(self, patient_id, fact_id, **query):
        return self._get(_patient(patient_id, "facts/" + _seg(fact_id) + "/related"), **query)

    def correct_fact(self, patient_id, fact_id, **correction):
        return self._post(_patient(patient_id, "facts/" + _seg(fact_id) + "/corrections"), correction)

    def review_fact(self, patient_id, fact_id, decision):
        return self._post(_patient(patient_id, "facts/" + _seg(fact_id) + "/reviews"), {"decision": decision})

    def summary(self, patient_id, sections=None):
        return self._get(_patient(patient_id, "summary"), sections=sections)

    def timeline(self, patient_id, **query):
        return self._get(_patient(patient_id, "timeline"), **query)

    def tags(self, **query):
        return self._get("/v1/tags", **query)

    # -- ownership -------------------------------------------------------

    def set_name(self, patient_id, name):
        return self.request("PUT", _patient(patient_id, "name"), body={"name": name})

    def inbox(self, patient_id):
        return self._get(_patient(patient_id, "inbox"))

    def accept_held(self, patient_id, source_id):
        return self._post(_patient(patient_id, "inbox/" + _seg(source_id) + "/acceptance"))

    def grants(self, patient_id):
        return self._get(_patient(patient_id, "grants"))["grants"]

    def create_grant(self, patient_id, principal_id, role, **options):
        """Give a principal access: role caregiver, viewer or app; scope,
        can_write, starts_at, expires_at (required for apps)."""
        return self._post(_patient(patient_id, "grants"), dict(options, principal_id=principal_id, role=role))

    def revoke_grant(self, patient_id, grant_id):
        return self._post(_patient(patient_id, "grants/" + _seg(grant_id) + "/revocation"))

    def access_log(self, patient_id, limit=None, offset=None):
        return self._get(_patient(patient_id, "access-log"), limit=limit, offset=offset)

    # -- sharing ---------------------------------------------------------

    def visit_summary(self, patient_id):
        return self._get(_patient(patient_id, "visit-summary"))

    def create_share(self, patient_id, expires_at, passcode=None, leave_out=None):
        """Freeze the visit summary into a link. The answer's key is shown once;
        noemr.shares.link builds the link from it."""
        body = {"expires_at": expires_at}
        if passcode:
            body["passcode"] = passcode
        if leave_out:
            body["leave_out"] = list(leave_out)
        return self._post(_patient(patient_id, "shares"), body)

    def list_shares(self, patient_id):
        return self._get(_patient(patient_id, "shares"))["shares"]

    def end_share(self, patient_id, share_id):
        return self._post(_patient(patient_id, "shares/" + _seg(share_id) + "/revocation"))

    def open_share(self, share_id, passcode="", viewer_name=""):
        """Fetch a share's encrypted copy (no token needed); decrypt it with
        noemr.shares.decrypt."""
        return self.request("POST", "/v1/shares/" + _seg(share_id) + "/open",
                            body={"passcode": passcode, "viewer_name": viewer_name}, raw=True, auth=False)

    # -- leaving ---------------------------------------------------------

    def create_export(self, patient_id, passphrase=None):
        return self._post(_patient(patient_id, "exports"), {"passphrase": passphrase} if passphrase else {})

    def download_export(self, patient_id, export_id):
        return self.request("GET", _patient(patient_id, "exports/" + _seg(export_id)), raw=True)

    def fhir(self, patient_id):
        """The record as a FHIR R4 Bundle."""
        return self._get(_patient(patient_id, "fhir"))

    def request_deletion(self, patient_id):
        """Lock the record now and erase it after the deletion window. Needs a
        sign-in within the last 10 minutes."""
        return self._post(_patient(patient_id, "deletion"), {"confirm_patient_id": patient_id})

    def cancel_deletion(self, patient_id):
        return self.request("DELETE", _patient(patient_id, "deletion"))


def _seg(v):
    return urllib.parse.quote(str(v), safe="")


def _patient(patient_id, rest):
    return "/v1/patients/" + _seg(patient_id) + "/" + rest


def _query(query):
    pairs = []
    for k, v in (query or {}).items():
        if v is None or v is False or v == "" or v == [] or v == ():
            continue
        if v is True:
            v = "true"
        elif isinstance(v, (list, tuple)):
            v = ",".join(str(x) for x in v)
        pairs.append((k, str(v)))
    return urllib.parse.urlencode(pairs)


def _api_error(e, method, path):
    code, message, details = "", "", {}
    try:
        err = json.loads(e.read()).get("error") or {}
        code, message, details = err.get("code", ""), err.get("message", ""), err.get("details") or {}
    except (ValueError, AttributeError):
        pass
    retry = e.headers.get("Retry-After") if e.headers else None
    route = "/".join(path.split("?")[0].split("/")[:_ROUTE_IDS])
    return APIError(e.code, code, message or f"{method} {route}", details,
                    int(retry) if retry and retry.isdigit() else None)
