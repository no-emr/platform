import { APIError } from "./errors.ts";

export type JSONValue = null | boolean | number | string | JSONValue[] | { [k: string]: JSONValue };
export type JSONObject = { [k: string]: any };
type Query = Record<string, string | number | boolean | string[] | undefined | null>;

export interface ClientOptions {
  /** A system key (nmr_...) or a person's or app's sign-in token */
  token?: string;
  /** Replace fetch (tests, proxies) */
  fetch?: typeof fetch;
  /** Milliseconds before a request is abandoned (default 30000) */
  timeoutMs?: number;
}

export interface UploadOptions {
  documentType?: string;
  note?: string;
  clientRef?: string;
  sender?: string;
  /** Repeating a key returns the first upload's result and stores nothing new */
  idempotencyKey?: string;
}

/**
 * A client for one NoEMR API. Methods return the API's JSON; docs/api/API.md
 * describes each shape. Works in Node 20+ and browsers (fetch, WebCrypto).
 */
export class Client {
  readonly baseURL: string;
  readonly token?: string;
  private readonly fetchFn: typeof fetch;
  private readonly timeoutMs: number;

  constructor(baseURL: string, options: ClientOptions = {}) {
    this.baseURL = baseURL.replace(/\/+$/, "");
    this.token = options.token;
    this.fetchFn = options.fetch ?? globalThis.fetch.bind(globalThis);
    this.timeoutMs = options.timeoutMs ?? 30000;
  }

  /** A client for the same API with another token */
  withToken(token: string): Client {
    return new Client(this.baseURL, { token, fetch: this.fetchFn, timeoutMs: this.timeoutMs });
  }

  async request(method: string, path: string, init: {
    json?: unknown; body?: BodyInit; contentType?: string; headers?: Record<string, string>; query?: Query; raw?: boolean; auth?: boolean;
  } = {}): Promise<any> {
    const q = encodeQuery(init.query);
    const headers: Record<string, string> = { Accept: "application/json", ...(init.headers ?? {}) };
    if (init.auth !== false && this.token) headers.Authorization = "Bearer " + this.token;
    let body = init.body;
    if (init.json !== undefined) {
      body = JSON.stringify(init.json);
      headers["Content-Type"] = "application/json";
    } else if (init.contentType) {
      headers["Content-Type"] = init.contentType;
    }
    const res = await this.fetchFn(this.baseURL + path + (q ? "?" + q : ""), {
      method, headers, body, signal: AbortSignal.timeout(this.timeoutMs),
    });
    if (!res.ok) throw await apiError(res, method, path);
    if (init.raw) return new Uint8Array(await res.arrayBuffer());
    const text = await res.text();
    return text ? JSON.parse(text) : null;
  }

  private get(path: string, query?: Query) { return this.request("GET", path, { query }); }
  private post(path: string, json: unknown = {}) { return this.request("POST", path, { json }); }

  // identity and records
  async me(): Promise<string> { return (await this.get("/v1/me")).principal_id; }
  organization() { return this.get("/v1/organization"); }
  /** Start a personal record (role owner) or one for someone else (custodian) */
  startRecord(fields: { role?: "owner" | "custodian"; date_of_birth?: string; sex?: string; legal_authority?: string } = {}) {
    return this.post("/v1/patients", { role: "owner", ...fields });
  }
  /** Find or create a patient by identifiers (system key) */
  resolvePatient(identifiers: { kind: string; value: string }[], extra: { date_of_birth?: string; sex?: string } = {}) {
    return this.post("/v1/patients", { identifiers, ...extra });
  }
  listPatients(query: { limit?: number; offset?: number } = {}) { return this.get("/v1/patients", query); }

  // documents
  /** Upload a photo, PDF, audio, FHIR bundle, HL7 v2 message or text; the outcome arrives as extraction.completed */
  uploadDocument(patientID: string, data: Uint8Array | Blob | string, mimeType: string, opts: UploadOptions = {}) {
    return this.request("POST", patient(patientID, "documents"), {
      body: data as BodyInit, contentType: mimeType,
      headers: opts.idempotencyKey ? { "Idempotency-Key": opts.idempotencyKey } : undefined,
      query: { document_type: opts.documentType, note: opts.note, client_ref: opts.clientRef, sender: opts.sender },
    });
  }
  getDocument(patientID: string, sourceID: string) { return this.get(patient(patientID, "documents/" + seg(sourceID))); }
  listDocuments(patientID: string, query: { limit?: number; offset?: number } = {}) { return this.get(patient(patientID, "documents"), query); }
  downloadDocument(patientID: string, sourceID: string): Promise<Uint8Array> {
    return this.request("GET", patient(patientID, "documents/" + seg(sourceID) + "/content"), { raw: true });
  }
  /** Remove a document and every fact read from it (owner or custodian) */
  removeDocument(patientID: string, sourceID: string) { return this.request("DELETE", patient(patientID, "documents/" + seg(sourceID))); }

  // facts
  /** Store structured facts; an unknown tag or a failed rule refuses the whole write (INVALID_FACTS) */
  recordFacts(patientID: string, facts: JSONObject[], opts: { label?: string; idempotencyKey?: string } = {}) {
    return this.request("POST", patient(patientID, "facts"), {
      json: opts.label ? { facts, label: opts.label } : { facts },
      headers: opts.idempotencyKey ? { "Idempotency-Key": opts.idempotencyKey } : undefined,
    });
  }
  /** fact_types, tags_any, tags_all, tags_exclude, assertions (lists), start_date, end_date, order_by, min_confidence, include_links, limit, offset, ... */
  getFacts(patientID: string, query: Query = {}) { return this.get(patient(patientID, "facts"), query); }
  relatedFacts(patientID: string, factID: string, query: Query = {}) { return this.get(patient(patientID, "facts/" + seg(factID) + "/related"), query); }
  correctFact(patientID: string, factID: string, correction: JSONObject) { return this.post(patient(patientID, "facts/" + seg(factID) + "/corrections"), correction); }
  reviewFact(patientID: string, factID: string, decision: string) { return this.post(patient(patientID, "facts/" + seg(factID) + "/reviews"), { decision }); }
  summary(patientID: string, sections?: string[]) { return this.get(patient(patientID, "summary"), { sections }); }
  timeline(patientID: string, query: Query = {}) { return this.get(patient(patientID, "timeline"), query); }
  tags(query: Query = {}) { return this.get("/v1/tags", query); }

  // ownership
  setName(patientID: string, name: string) { return this.request("PUT", patient(patientID, "name"), { json: { name } }); }
  inbox(patientID: string) { return this.get(patient(patientID, "inbox")); }
  acceptHeld(patientID: string, sourceID: string) { return this.post(patient(patientID, "inbox/" + seg(sourceID) + "/acceptance")); }
  async grants(patientID: string): Promise<JSONObject[]> { return (await this.get(patient(patientID, "grants"))).grants; }
  /** role caregiver, viewer or app; scope, can_write, starts_at, expires_at (required for apps) */
  createGrant(patientID: string, grant: { principal_id: string; role: string; scope?: string; can_write?: boolean; starts_at?: string; expires_at?: string }) {
    return this.post(patient(patientID, "grants"), grant);
  }
  revokeGrant(patientID: string, grantID: string) { return this.post(patient(patientID, "grants/" + seg(grantID) + "/revocation")); }
  accessLog(patientID: string, query: { limit?: number; offset?: number } = {}) { return this.get(patient(patientID, "access-log"), query); }

  // sharing
  visitSummary(patientID: string) { return this.get(patient(patientID, "visit-summary")); }
  /** Freeze the visit summary into a link. The answer's key is shown once; shareLink builds the link */
  createShare(patientID: string, share: { expires_at: string; passcode?: string; leave_out?: string[] }) { return this.post(patient(patientID, "shares"), share); }
  async listShares(patientID: string): Promise<JSONObject[]> { return (await this.get(patient(patientID, "shares"))).shares; }
  endShare(patientID: string, shareID: string) { return this.post(patient(patientID, "shares/" + seg(shareID) + "/revocation")); }
  /** Fetch a share's encrypted copy (no token is sent); open it with decryptShare */
  openShare(shareID: string, passcode = "", viewerName = ""): Promise<Uint8Array> {
    return this.request("POST", "/v1/shares/" + seg(shareID) + "/open", { json: { passcode, viewer_name: viewerName }, raw: true, auth: false });
  }

  // leaving
  createExport(patientID: string, passphrase?: string) { return this.post(patient(patientID, "exports"), passphrase ? { passphrase } : {}); }
  downloadExport(patientID: string, exportID: string): Promise<Uint8Array> { return this.request("GET", patient(patientID, "exports/" + seg(exportID)), { raw: true }); }
  /** The record as a FHIR R4 Bundle */
  fhir(patientID: string) { return this.get(patient(patientID, "fhir")); }
  /** Lock the record now, erase it after the deletion window; needs a sign-in within 10 minutes */
  requestDeletion(patientID: string) { return this.post(patient(patientID, "deletion"), { confirm_patient_id: patientID }); }
  cancelDeletion(patientID: string) { return this.request("DELETE", patient(patientID, "deletion")); }
}

function seg(v: string): string { return encodeURIComponent(v); }
function patient(id: string, rest: string): string { return "/v1/patients/" + seg(id) + "/" + rest; }

function encodeQuery(q?: Query): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(q ?? {})) {
    if (v === undefined || v === null || v === false || v === "" || (Array.isArray(v) && v.length === 0)) continue;
    p.append(k, v === true ? "true" : Array.isArray(v) ? v.join(",") : String(v));
  }
  return p.toString();
}

async function apiError(res: Response, method: string, path: string): Promise<APIError> {
  let code = "", message = "", details: Record<string, unknown> = {};
  try {
    const e = (await res.json())?.error ?? {};
    code = e.code ?? ""; message = e.message ?? ""; details = e.details ?? {};
  } catch { /* not JSON */ }
  const retry = Number(res.headers.get("Retry-After"));
  const route = path.split("?")[0].split("/").slice(0, 3).join("/");
  return new APIError(res.status, code, message || `${method} ${route}`, details, retry > 0 ? retry : undefined);
}
