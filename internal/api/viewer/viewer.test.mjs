// node --test internal/api/viewer/viewer.test.mjs
// Decrypts the copy Go sealed in internal/share/testdata/share-vector.json
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const here = (p) => fileURLToPath(new URL(p, import.meta.url));
new Function(readFileSync(here("./viewer.js"), "utf8"))();
const { decrypt, fromBase64url } = globalThis.noemrViewer;
const v = JSON.parse(readFileSync(here("../../share/testdata/share-vector.json"), "utf8"));
const sealed = Uint8Array.from(Buffer.from(v.sealed, "base64"));

test("opens the copy Go sealed", async () => {
  const copy = await decrypt(fromBase64url(v.key), v.share_id, sealed.buffer);
  assert.equal(copy.summary.sections[0].items[0].raw_name, v.expect_raw_name);
  assert.equal(Buffer.from(copy.documents[0].content, "base64").toString(), "synthetic test document");
});

test("refuses another share ID", async () => {
  await assert.rejects(decrypt(fromBase64url(v.key), v.share_id.replace("a", "b"), sealed.buffer));
});

test("refuses another key", async () => {
  const key = fromBase64url(v.key);
  key[0] ^= 1;
  await assert.rejects(decrypt(key, v.share_id, sealed.buffer));
});
