# NoEMR for TypeScript

A small client for the [NoEMR platform](https://github.com/no-emr/platform)
API, with no dependencies. It uses `fetch` and WebCrypto, so it runs in
Node 20+, Deno, Bun and browsers.

```sh
npm install @no-emr/platform
```

```ts
import { Client, parseWebhook, parseShareLink, decryptShare } from "@no-emr/platform";

const c = new Client("https://api.example.org", { token: process.env.NOEMR_API_KEY });

const p = await c.resolvePatient([{ kind: "mrn", value: "MRN-1" }]);
await c.uploadDocument(p.patient_id, pdfBytes, "application/pdf", { idempotencyKey: "lab-42" });
// the outcome arrives as an extraction.completed webhook

const facts = await c.getFacts(p.patient_id, { fact_types: ["FACT_LAB"], limit: 20 });
```

Errors from the API throw `APIError`, with `status`, `code`, `message`,
`details` and `retryAfter`.

**Webhooks.** Verify each delivery over the raw body before you parse it:

```ts
const event = await parseWebhook(secret, req.headers["noemr-signature"], rawBody);
```

**Share links.** The key is in the link's fragment and never goes to the server:

```ts
const [shareID, key] = parseShareLink(link);
const copy = await decryptShare(key, shareID, await c.openShare(shareID, "123456"));
```

Methods return the API's JSON. [docs/api/API.md](../../docs/api/API.md)
describes every route and shape.

Tests (Node 22.6 or later): `npm test`. Build: `npm install && npm run build`.
