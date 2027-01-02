import { InvalidSignature } from "./errors.ts";

export const SIGNATURE_HEADER = "NoEMR-Signature";
/** Seconds a delivery's signature stays valid */
export const DEFAULT_TOLERANCE = 300;

const enc = new TextEncoder();

/**
 * Check a delivery's NoEMR-Signature over the raw body, exactly as received,
 * before parsing it. Throws InvalidSignature.
 */
export async function verifyWebhook(secret: string, header: string | null | undefined, body: string | Uint8Array,
  opts: { now?: number; tolerance?: number } = {}): Promise<void> {
  if (!secret) throw new InvalidSignature("no secret configured");
  let ts = "";
  const sigs: Uint8Array[] = [];
  for (const part of (header ?? "").split(",")) {
    const [name, value = ""] = part.trim().split("=", 2);
    if (name === "t") ts = value;
    else if (name === "v1" && /^[0-9a-f]{64}$/i.test(value)) sigs.push(hex(value));
  }
  if (!ts || sigs.length === 0) throw new InvalidSignature("malformed signature header");
  const at = Number(ts);
  const now = opts.now ?? Date.now() / 1000;
  if (!Number.isInteger(at) || Math.abs(now - at) > (opts.tolerance ?? DEFAULT_TOLERANCE)) {
    throw new InvalidSignature("timestamp outside tolerance");
  }
  const raw = typeof body === "string" ? enc.encode(body) : body;
  const key = await crypto.subtle.importKey("raw", enc.encode(secret), { name: "HMAC", hash: "SHA-256" }, false, ["verify"]);
  const signed = new Uint8Array(ts.length + 1 + raw.length);
  signed.set(enc.encode(ts + "."), 0);
  signed.set(raw, ts.length + 1);
  for (const sig of sigs) {
    // crypto.subtle.verify compares in constant time
    if (await crypto.subtle.verify("HMAC", key, sig as BufferSource, signed)) return;
  }
  throw new InvalidSignature("signature mismatch");
}

/** verifyWebhook, then decode the event */
export async function parseWebhook(secret: string, header: string | null | undefined, body: string | Uint8Array,
  opts: { now?: number; tolerance?: number } = {}): Promise<any> {
  await verifyWebhook(secret, header, body, opts);
  return JSON.parse(typeof body === "string" ? body : new TextDecoder().decode(body));
}

function hex(s: string): Uint8Array {
  const out = new Uint8Array(s.length / 2);
  for (let i = 0; i < out.length; i++) out[i] = parseInt(s.slice(i * 2, i * 2 + 2), 16);
  return out;
}
