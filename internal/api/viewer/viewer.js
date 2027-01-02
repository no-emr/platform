// NoEMR share viewer. The link is /s/<share_id>#<key>: browsers never send
// the fragment to the server, so the key stays in this page. The page posts
// the passcode to /v1/shares/<share_id>/open, gets the encrypted copy, and
// decrypts it with WebCrypto. Copy format (docs/api/SHARES.md):
//
//   "NOEMRS01" | nonce (12 bytes) | AES-256-GCM ciphertext and tag
//
// with "noemr-share/v1|<share_id>" as additional data. Everything shown is
// set as text, never as HTML.
"use strict";

(function () {
  const MAGIC = "NOEMRS01";
  const NONCE = 12;

  const $ = (id) => document.getElementById(id);

  function el(tag, opts, children) {
    const node = document.createElement(tag);
    if (opts) {
      if (opts.cls) node.className = opts.cls;
      if (opts.text !== undefined) node.textContent = String(opts.text);
      if (opts.attrs) for (const [k, v] of Object.entries(opts.attrs)) node.setAttribute(k, v);
    }
    for (const c of children || []) if (c) node.appendChild(c);
    return node;
  }

  function show(id) {
    for (const s of ["unlock", "problem", "summary"]) $(s).hidden = s !== id;
  }

  function problem(title, text) {
    $("problem-title").textContent = title;
    $("problem-text").textContent = text;
    show("problem");
  }

  // base64url without padding, as the server returns the key
  function fromBase64url(s) {
    const b64 = s.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((s.length + 3) % 4);
    const bin = atob(b64);
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out;
  }

  function fromBase64(s) {
    const bin = atob(s);
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out;
  }

  async function decrypt(keyBytes, shareID, sealed) {
    const bytes = new Uint8Array(sealed);
    const head = new TextDecoder().decode(bytes.slice(0, MAGIC.length));
    if (bytes.length < MAGIC.length + NONCE + 16 || head !== MAGIC) throw new Error("not a share copy");
    const key = await crypto.subtle.importKey("raw", keyBytes, { name: "AES-GCM" }, false, ["decrypt"]);
    const plain = await crypto.subtle.decrypt(
      {
        name: "AES-GCM",
        iv: bytes.slice(MAGIC.length, MAGIC.length + NONCE),
        additionalData: new TextEncoder().encode("noemr-share/v1|" + shareID),
        tagLength: 128,
      },
      key,
      bytes.slice(MAGIC.length + NONCE),
    );
    const copy = JSON.parse(new TextDecoder().decode(plain));
    if (copy.format !== "noemr-share" || copy.version !== 1) throw new Error("unknown share format");
    return copy;
  }

  const STATES = {
    recorded: "Recorded",
    none_known: "None known",
    not_recorded: "Not recorded",
    needs_review: "Needs review",
  };

  function itemLine(it, docIndex) {
    const parts = [];
    if (it.value !== undefined && it.value !== null) parts.push(it.value + (it.unit ? " " + it.unit : ""));
    if (it.details) for (const [k, v] of Object.entries(it.details)) parts.push(k.replace(/_/g, " ") + ": " + v);
    if (it.status) parts.push(it.status.replace(/_/g, " "));
    if (it.date) parts.push(it.date);
    const name = el("span", { cls: "name", text: it.raw_name });
    const flag = it.needs_review ? el("span", { cls: "flag", text: "not confirmed" }) : null;
    const facts = parts.length ? el("div", { cls: "facts", text: parts.join(" · ") }) : null;
    let cite = null;
    const n = docIndex.get(it.source_id);
    if (n !== undefined) {
      cite = el("div", { cls: "cite" }, [el("a", { text: "Source: document " + (n + 1), attrs: { href: "#doc-" + (n + 1) } })]);
    }
    return [name, flag, facts, cite];
  }

  function renderSection(sec, docIndex) {
    const head = el("div", { cls: "section-head" }, [
      el("h2", { text: sec.title }),
      el("span", { cls: "state " + sec.state, text: STATES[sec.state] || sec.state }),
    ]);
    const box = el("section", { cls: "section" }, [head]);
    const items = sec.items || [];
    if (items.length) {
      const ul = el("ul", { cls: "items" });
      for (const it of items) {
        const li = el("li", null, itemLine(it, docIndex));
        if (it.also_recorded && it.also_recorded.length) {
          const also = el("div", { cls: "also" }, [el("div", { text: "Also recorded by other sources:" })]);
          for (const o of it.also_recorded) also.appendChild(el("div", null, itemLine(o, docIndex)));
          li.appendChild(also);
        }
        ul.appendChild(li);
      }
      box.appendChild(ul);
    } else if (sec.state === "not_recorded") {
      box.appendChild(el("p", { cls: "empty", text: "Nothing recorded. This is not evidence that there is none." }));
    }
    if (sec.absent && sec.absent.length) {
      box.appendChild(el("div", { cls: "absent", text: "Stated as none: " + sec.absent.map((a) => a.raw_name).join("; ") }));
    }
    if (sec.more) box.appendChild(el("p", { cls: "empty", text: sec.more + " more not shown." }));
    return box;
  }

  function renderDocuments(docs) {
    const list = $("documents");
    docs.forEach((d, i) => {
      const bytes = fromBase64(d.content || "");
      const url = URL.createObjectURL(new Blob([bytes], { type: d.mime_type || "application/octet-stream" }));
      const box = el("div", { cls: "doc section", attrs: { id: "doc-" + (i + 1) } }, [el("h2", { text: "Document " + (i + 1) })]);
      if (/^image\/(png|jpeg|gif|webp)$/.test(d.mime_type)) {
        box.appendChild(el("img", { attrs: { src: url, alt: "Original document " + (i + 1) } }));
      }
      const ext = (d.mime_type || "").split("/")[1] || "bin";
      box.appendChild(el("p", null, [el("a", { text: "Download (" + (d.mime_type || "file") + ")", attrs: { href: url, download: "document-" + (i + 1) + "." + ext } })]));
      list.appendChild(box);
    });
    $("originals").hidden = docs.length === 0;
  }

  function render(copy) {
    const s = copy.summary || {};
    const docs = copy.documents || [];
    const docIndex = new Map(docs.map((d, i) => [d.source_id, i]));
    const when = s.generated_at ? new Date(s.generated_at) : null;
    $("generated").textContent = when ? "Summary made " + when.toLocaleString() + ". Facts recorded later are not in it." : "";
    if (s.left_out) {
      $("left-out").textContent = "The patient left " + s.left_out + (s.left_out === 1 ? " item" : " items") + " out of this copy.";
      $("left-out").hidden = false;
    }
    const sections = $("sections");
    for (const sec of s.sections || []) sections.appendChild(renderSection(sec, docIndex));
    renderDocuments(docs);
    show("summary");
  }

  async function open(shareID, keyBytes, passcode, viewerName) {
    const res = await fetch("/v1/shares/" + encodeURIComponent(shareID) + "/open", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ passcode: passcode, viewer_name: viewerName }),
      credentials: "omit",
      cache: "no-store",
      referrerPolicy: "no-referrer",
    });
    if (res.ok) return { copy: await decrypt(keyBytes, shareID, await res.arrayBuffer()) };
    let code = "";
    try {
      code = (await res.json()).error.code;
    } catch (e) {
      /* not JSON */
    }
    return { status: res.status, code: code };
  }

  function start() {
    const match = location.pathname.match(/^\/s\/([0-9a-fA-F-]{36})\/?$/);
    let key = location.hash.replace(/^#/, "").replace(/^key=/, "");
    // Keep the key out of the address bar once read
    if (location.hash) history.replaceState(null, "", location.pathname);
    if (!match) return problem("This link is not complete", "The address should look like /s/<share ID>#<key>.");
    const shareID = match[1].toLowerCase();
    let keyBytes;
    try {
      keyBytes = fromBase64url(key);
    } catch (e) {
      keyBytes = null;
    }
    key = "";
    if (!keyBytes || keyBytes.length !== 32) {
      return problem("This link is missing its key", "Ask the patient to send the whole link again: the part after # is the key.");
    }
    if (!window.crypto || !crypto.subtle) {
      return problem("This browser cannot decrypt the summary", "Open the link over HTTPS in a current browser.");
    }

    $("print-button").addEventListener("click", () => window.print());
    const form = $("unlock-form");
    const err = $("unlock-error");
    form.addEventListener("submit", async (ev) => {
      ev.preventDefault();
      err.hidden = true;
      $("open-button").disabled = true;
      try {
        const r = await open(shareID, keyBytes, $("passcode").value, $("viewer-name").value.trim());
        if (r.copy) return render(r.copy);
        switch (r.code || r.status) {
          case "PASSCODE_REQUIRED":
            err.textContent = "This link needs the passcode the patient gave you.";
            err.hidden = false;
            $("passcode").focus();
            break;
          case "WRONG_PASSCODE":
            err.textContent = "That passcode is wrong. After too many wrong tries the link stops working.";
            err.hidden = false;
            break;
          case "SHARE_DISABLED":
            problem("This link was disabled", "Too many wrong passcodes were tried. Ask the patient for a new link.");
            break;
          case "SHARE_NOT_FOUND":
            problem("This link has expired or was ended", "Ask the patient for a new link if you still need it.");
            break;
          case "RATE_LIMITED":
            err.textContent = "Too many attempts. Wait a while and try again.";
            err.hidden = false;
            break;
          default:
            err.textContent = "The summary could not be opened (" + (r.code || r.status) + "). Try again later.";
            err.hidden = false;
        }
      } catch (e) {
        problem("The summary could not be decrypted", "The key in the link does not open this copy. Ask the patient to send the whole link again.");
      } finally {
        $("open-button").disabled = false;
      }
    });
    show("unlock");
    $("viewer-name").focus();
  }

  // Under Node (the test against internal/share/testdata/share-vector.json)
  // there is no page: expose the decryption only
  if (typeof document === "undefined") {
    globalThis.noemrViewer = { decrypt: decrypt, fromBase64url: fromBase64url };
    return;
  }
  start();
})();
