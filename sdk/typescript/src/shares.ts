import { ShareError } from "./errors.ts";

const MAGIC = "NOEMRS01";
const NONCE = 12;

export interface ShareCopy {
  format: "noemr-share";
  version: 1;
  summary: any;
  /** Each cited original; content is base64 */
  documents: { source_id: string; mime_type: string; content: string }[];
}

/** [shareID, key] from a share link: <api>/s/<share_id>#<key> */
export function parseShareLink(link: string): [string, string] {
  const u = new URL(link);
  const parts = u.pathname.split("/").filter(Boolean);
  const frag = u.hash.replace(/^#/, "");
  if (parts.length < 2 || parts[parts.length - 2] !== "s" || !frag) throw new ShareError("not a share link");
  return [decodeURIComponent(parts[parts.length - 1]), frag.startsWith("key=") ? frag.slice(4) : frag];
}

/** The link to give the person who opens the share */
export function shareLink(baseURL: string, shareID: string, key: string): string {
  return baseURL.replace(/\/+$/, "") + "/s/" + encodeURIComponent(shareID) + "#" + key;
}

/** Decrypt an encrypted copy (from Client.openShare). The key never goes to the server. */
export async function decryptShare(key: string, shareID: string, sealed: Uint8Array): Promise<ShareCopy> {
  let k: Uint8Array;
  try { k = fromBase64url(key); } catch { throw new ShareError("malformed key"); }
  const magic = new TextEncoder().encode(MAGIC);
  if (k.length !== 32 || sealed.length < magic.length + NONCE || !magic.every((b, i) => sealed[i] === b)) {
    throw new ShareError("not a share copy");
  }
  let plain: ArrayBuffer;
  try {
    const ck = await crypto.subtle.importKey("raw", k as BufferSource, "AES-GCM", false, ["decrypt"]);
    plain = await crypto.subtle.decrypt({
      name: "AES-GCM",
      iv: sealed.slice(magic.length, magic.length + NONCE),
      additionalData: new TextEncoder().encode("noemr-share/v1|" + shareID),
    }, ck, sealed.slice(magic.length + NONCE));
  } catch {
    throw new ShareError("the copy does not open with this key");
  }
  const copy = JSON.parse(new TextDecoder().decode(plain));
  if (copy.format !== "noemr-share" || copy.version !== 1) throw new ShareError("unknown share format");
  return copy;
}

function fromBase64url(s: string): Uint8Array {
  const b64 = s.replace(/-/g, "+").replace(/_/g, "/") + "=".repeat((4 - (s.length % 4)) % 4);
  const bin = atob(b64);
  return Uint8Array.from(bin, (c) => c.charCodeAt(0));
}
