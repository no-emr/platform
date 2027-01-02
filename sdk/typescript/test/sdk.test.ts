import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";

import { APIError, Client, InvalidSignature, ShareError, decryptShare, parseShareLink, parseWebhook, shareLink, verifyWebhook } from "../src/index.ts";

const root = new URL("../../../", import.meta.url);
const vector = (p: string) => JSON.parse(readFileSync(new URL(p, root), "utf8"));

// The same vector the Go verifier checks (pkg/events/testdata)
test("webhook vector verifies", async () => {
  const v = vector("pkg/events/testdata/webhook-vector.json");
  const event = await parseWebhook(v.secret, v.header, v.body, { now: v.timestamp + 60 });
  assert.equal(event.type, "extraction.completed");
  const bad: [string, string, string, number][] = [
    [v.secret, v.header, v.body + " ", v.timestamp],
    ["whsec_other", v.header, v.body, v.timestamp],
    [v.secret, v.header, v.body, v.timestamp + 301],
    [v.secret, "t=" + v.timestamp, v.body, v.timestamp],
    ["", v.header, v.body, v.timestamp],
  ];
  for (const [secret, header, body, now] of bad) {
    await assert.rejects(verifyWebhook(secret, header, body, { now }), InvalidSignature);
  }
});

// The same copy the Go reader and the browser viewer open (internal/share/testdata)
test("share vector opens, bound to its share and key", async () => {
  const v = vector("internal/share/testdata/share-vector.json");
  const sealed = Uint8Array.from(Buffer.from(v.sealed, "base64"));
  const copy = await decryptShare(v.key, v.share_id, sealed);
  assert.equal(copy.summary.sections[0].items[0].raw_name, v.expect_raw_name);
  assert.equal(copy.documents.length, 1);
  await assert.rejects(decryptShare(v.key, v.share_id.replace("a", "b"), sealed), ShareError);
  await assert.rejects(decryptShare("A".repeat(43), v.share_id, sealed), ShareError);
  await assert.rejects(decryptShare(v.key, v.share_id, sealed.slice(0, 10)), ShareError);

  const link = shareLink("https://api.example.org/", v.share_id, v.key);
  assert.deepEqual(parseShareLink(link), [v.share_id, v.key]);
  assert.deepEqual(parseShareLink(link.replace("#", "#key=")), [v.share_id, v.key]);
  assert.throws(() => parseShareLink("https://api.example.org/s/abc"), ShareError);
});

test("client requests", async (t) => {
  const seen: { method: string; url: string; headers: Record<string, any>; body: Buffer }[] = [];
  const server = createServer((req, res) => {
    const chunks: Buffer[] = [];
    req.on("data", (c) => chunks.push(c));
    req.on("end", () => {
      const body = Buffer.concat(chunks);
      seen.push({ method: req.method!, url: req.url!, headers: req.headers, body });
      const json = (status: number, obj: unknown) => { res.writeHead(status, { "Content-Type": "application/json" }); res.end(JSON.stringify(obj)); };
      if (req.url === "/v1/me") return json(200, { principal_id: "pr1" });
      if (req.url!.startsWith("/v1/patients/p1/documents")) return json(202, { source_id: "s1" });
      if (req.url === "/v1/patients/p1/facts" && req.method === "POST") {
        return json(400, { error: { code: "INVALID_FACTS", message: "unknown tag", details: { tags: ["NOT_A_TAG"] } } });
      }
      if (req.url!.startsWith("/v1/patients/p1/facts")) return json(200, { facts: [] });
      if (req.url!.startsWith("/v1/shares/")) { res.writeHead(200, { "Content-Type": "application/octet-stream" }); return res.end("NOEMRS01sealed"); }
      res.writeHead(429, { "Retry-After": "7" }); res.end();
    });
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  t.after(() => server.close());
  const c = new Client(`http://127.0.0.1:${(server.address() as AddressInfo).port}/`, { token: "nmr_test" });

  assert.equal(await c.me(), "pr1");
  assert.equal(seen[0].headers.authorization, "Bearer nmr_test");

  await c.uploadDocument("p1", new Uint8Array([37, 80, 68, 70]), "application/pdf", { documentType: "lab_pdf", clientRef: "r 1", idempotencyKey: "lab-42" });
  const up = seen[1];
  assert.equal(up.url, "/v1/patients/p1/documents?document_type=lab_pdf&client_ref=r+1");
  assert.equal(up.headers["content-type"], "application/pdf");
  assert.equal(up.headers["idempotency-key"], "lab-42");
  assert.equal(up.body.toString(), "%PDF");

  await c.getFacts("p1", { fact_types: ["FACT_LAB", "FACT_VITAL"], include_links: true, needs_review: false, limit: 5 });
  assert.equal(seen[2].url, "/v1/patients/p1/facts?fact_types=FACT_LAB%2CFACT_VITAL&include_links=true&limit=5");

  await assert.rejects(c.recordFacts("p1", [{ fact_type: "FACT_LAB", tags: ["NOT_A_TAG"] }]), (e: unknown) => {
    assert.ok(e instanceof APIError);
    assert.equal(e.status, 400); assert.equal(e.code, "INVALID_FACTS"); assert.deepEqual(e.details, { tags: ["NOT_A_TAG"] });
    return true;
  });
  await assert.rejects(c.tags(), (e: unknown) => e instanceof APIError && e.status === 429 && e.retryAfter === 7);

  const sealed = await c.openShare("sh/1", "123456");
  assert.equal(Buffer.from(sealed).toString(), "NOEMRS01sealed");
  const open = seen[seen.length - 1];
  assert.equal(open.url, "/v1/shares/sh%2F1/open");
  assert.equal(open.headers.authorization, undefined);
  assert.equal(JSON.parse(open.body.toString()).passcode, "123456");
});
