# NoEMR design

**Clinical facts from any source, in a record the person owns.**
Text notes, photos of prescriptions, PDF reports and structured records become clinical facts that keep their source. Any AI can read them; the person decides who else does.

This document is the design of the NoEMR platform: what it does, the rules it keeps, and why. It describes the complete platform, and not every part is in the current release. The README lists what is.

**Contents**

1. [Purpose](#1-purpose)
2. [Principles](#2-principles)
3. [Ownership](#3-ownership): [records](#31-one-person-one-record) · [people and roles](#32-people-and-roles) · [grants](#33-grants) · [access log](#34-access-log) · [sharing](#35-sharing) · [export](#36-export-and-import) · [deletion](#37-deletion)
4. [Getting data in](#4-getting-data-in)
5. [The fact model](#5-the-fact-model)
6. [Ontology and graph](#6-ontology-and-graph)
7. [Interfaces](#7-interfaces)
8. [Architecture](#8-architecture)
9. [Security and encryption](#9-security-and-encryption)
10. [Measuring quality](#10-measuring-quality)
11. [Safety and limits](#11-safety-and-limits)
12. [What you can build](#12-what-you-can-build)
13. [Contract and versions](#13-contract-and-versions)

---

## 1. Purpose

A person's health history is split across every place that ever treated them. Nobody holds all of it, so the patient or a family member carries paper, portal logins and memory from one doctor to the next.

People do not want a record for its own sake. They want the next doctor, or the next AI, to get it right. That takes one history that is:

- **complete enough to use**, including the paper, photos and PDFs that coded systems never capture;
- **corrected once**, so a mistake fixed today does not return tomorrow;
- **traceable**, so any statement can be checked against the document it came from;
- **controlled by the person**, who decides who sees it, for how long, and when it leaves or is deleted;
- **neutral**, so it is not tied to one hospital, phone or AI company.

NoEMR is the open source engine for that record. It turns documents and structured data into sourced facts, and lets the owner grant, share, export and delete.

**Why the name.** An EMR is a hospital's or clinic's record of its patients, built to run care there. NoEMR is the person's record of their own health, built to be asked, shared and taken along. The difference is whose record it is; the format only makes that workable. Hospitals will keep their EMRs, and a person's health history should not depend on one.

**Why not build on an EMR's structure?** Traditional records are code-first: data must fit a form and a code system before it can be stored. That works where billing pays someone to do the coding. Elsewhere the coded fields stay mostly empty and the real information stays in a note, a lab slip or a phone photo. NoEMR stores what was actually said and derives structure afterward.

**What NoEMR is not.** It is not a billing system, a national system of record, a diagnostic tool or a medical device. It does not replace a provider's own legal record. It stores, tags and links what sources say, and leaves clinical judgment to people and to the apps built on it.

## 2. Principles

Each principle is stated once here. The linked section says how it is enforced.

1. **The person owns the record.** Every read, share, export and deletion follows from that. ([§3](#3-ownership))
2. **Access is granted, limited and logged.** It has a named holder, a scope and an end. ([§3.3](#33-grants), [§3.4](#34-access-log))
3. **Leaving is a feature.** A person can take everything to another host and delete what they leave behind. ([§3.6](#36-export-and-import), [§3.7](#37-deletion))
4. **The source is the truth.** Facts are an index over original documents and never override them. ([§5](#5-the-fact-model))
5. **Never guess what could cause harm.** Missing polarity, unknown units and unclear doses are rejected or flagged, not filled in. ([§5.2](#52-the-envelope), [§5.4](#54-safety-critical-facts))
6. **Nothing is silently overwritten.** Corrections, reviews and removals are new entries. ([§5.3](#53-history-and-current-state))
7. **Codes are optional.** They can be exported, but are never needed to store something. ([§6](#6-ontology-and-graph))
8. **AI is a reader and writer, not an authority.** Agents work under grants, and what they write is attributed and checked. ([§7.2](#72-mcp))
9. **One record, any host.** Nothing in the design needs a central NoEMR service. ([§8.3](#83-hosting))
10. **Claim only what is proven.** What is built, measured and still missing is stated plainly. ([§10](#10-measuring-quality))

## 3. Ownership

Ownership has to mean something a person can use. In NoEMR it means seven things they can do:

| I can… | Because |
|---|---|
| have my own record | each person's record is isolated, with its own keys |
| collect | anyone I allow can add to it, and I accept what strangers send |
| ask | any AI I connect can read it and cite sources |
| grant | I give a person or app access, with limits, and end it |
| share | I send a link that shows a fixed copy and then expires |
| take it with me | one export holds everything, originals included |
| delete it | I start it myself, without asking an operator |

These are core features. A client may present them, but the platform enforces them, so every NoEMR host keeps the same promises.

### 3.1 One person, one record

A **record** is the unit of isolation, encryption, grants, export and deletion. A personal record is an organization of type `individual`, which holds exactly one patient: the owner. This is the default everywhere.

A family is several records plus grants between people. It is never one shared record. That way a mother keeps her own record while her daughter helps, and either can leave without taking the other's data.

Providers can also run NoEMR. An organization of type `clinic`, `hospital`, `care_home`, `laboratory` or `pharmacy` holds many patients, and `caregiver` suits a home-care service. The type is set once and never changes. In those records the organization is responsible for the data, so the owner rights in this section apply only to personal records. Records about the same person in different organizations are separate and are never merged automatically.

### 3.2 People and roles

People and apps are **principals**. A principal is identified by a sign-in provider (any OpenID Connect issuer), and NoEMR stores no passwords.

| Role | Read | Add and correct | Grant and share | Export | Delete record |
|---|---|---|---|---|---|
| `owner` | Yes | Yes | Yes | Yes | Yes |
| `custodian` | Yes | Yes | Yes | Yes | Only before the owner claims it |
| `caregiver` | Yes | Yes | No | No | No |
| `viewer` | Yes | No | No | No | No |
| `app` | As granted | As granted | No | No | No |

**Custodian: when a helper starts the record.** A daughter will often create her mother's record. She then holds it as `custodian`, and the record shows that it is unclaimed.

**Claiming.** The custodian sends the owner a one-time invitation. The owner signs in with it, and the custodian confirms. The custodian role then ends, and the owner decides whether to grant caregiver access. NoEMR does not collect identity documents or settle disputes. If the two disagree, nothing changes hands, the host follows its legal process, and the person can always start their own record.

**When someone cannot act for themselves,** the custodian stays, and the record notes the legal authority they rely on. NoEMR stores that statement but does not verify it.

**Children.** A parent or guardian is the custodian. When the child reaches the adult age the host has set for its country, NoEMR asks the custodian to hand the record over. New grants and shares stop until they do, or until they note legal authority to continue. Reading and adding still work, so care is not interrupted.

**Only the owner or custodian can grant.** A caregiver cannot pass access on, so the list of grants always shows everyone who can get in.

### 3.3 Grants

A grant says who may do what with one record, and until when.

```sql
principal         (id, kind,               -- person | app | share_link
                   issuer, subject)        -- from the sign-in provider

access_grant      (id, tenant_id, principal_id,
                   role,                   -- owner | custodian | caregiver | viewer | app
                   scope,                  -- record | summary
                   can_write,              -- apps only; other roles are fixed
                   starts_at, expires_at,
                   granted_by, created_at)

grant_revocation  (grant_id, revoked_by, revoked_at)   -- append-only
```

```mermaid
sequenceDiagram
    participant O as Owner
    participant N as NoEMR
    participant C as Caregiver or app
    O->>N: Grant access (role, scope, end date)
    C->>N: Request for a record, with sign-in token
    N->>N: Check for an active grant to that record
    N->>N: Write the access log entry
    N-->>C: Facts with their sources
    O->>N: End the grant
    C->>N: Next request
    N-->>C: Refused
```

- **A request names a record, and a grant must allow it.** One person may have grants to several records, such as their own and a parent's, so every request says which one it is for. The server checks for an active grant, then applies row-level security for that record. Naming a record without a grant gives nothing away, not even whether it exists.
- **Ending takes effect on the next request.** Every request checks the grant, so an unexpired sign-in token is not enough.
- **Every app grant and share has an end date.** Grants to people may be open-ended, and the owner sees them listed.
- **Two scopes only.** `record` is everything. `summary` is the visit summary only. Grants cannot hide a topic, because medicines and results can reveal it anyway, and a gap nobody mentions could mislead a doctor.
- **Ending access stops future reading.** It cannot recall what someone already saw or copied, and clients must say so.

API keys remain for systems such as a lab feed or an operator's integration. People and consumer apps do not receive them.

### 3.4 Access log

Every read of a personal record is written to an append-only `access_log`: who or which key, under which grant, what was opened, and when. It holds identifiers and counts, never clinical content.

- If the entry cannot be written, the read is refused.
- The owner can read the whole log.
- A share link opened without sign-in is logged with the time and any name the viewer typed. The log does not prove who that was.
- The log covers reads through NoEMR. It cannot show someone with direct access to the database or server, which is one reason a person may choose their own host.

### 3.5 Sharing

Sharing is for someone without an account, such as a doctor in a ten-minute visit. A share is a grant to a link, so expiry, ending and logging work as in §3.3 and §3.4.

**What is shared.** By default, a fixed copy of the visit summary that the owner has reviewed, plus only the source pages it cites. The viewer opens any fact to see the original. New facts do not appear in a share that has already been sent.

**The visit summary** fits one page and is built from facts by code, not written freely by a model. Each section is marked with one of four states:

| State | Meaning |
|---|---|
| Recorded | At least one current fact, with its source |
| None known | Someone stated that there are none |
| Not recorded | Nobody has said. This is not evidence of absence |
| Needs review | A fact failed a safety check and is unconfirmed |

Lists that disagree are shown side by side. The owner previews exactly what the viewer will see and can take items out. The summary then says that items were left out, without naming them. Summary templates are open and can be added per specialty.

**How the link works**

1. NoEMR encrypts the fixed copy with a random key made for this share.
2. The link, or its QR code, carries the share ID in the path and the key in the URL fragment. Browsers do not send the fragment to the server.
3. The server checks expiry, revocation and the passcode if one is set, logs the opening, and returns the encrypted copy.
4. The viewer's browser decrypts it.

A passcode has a lifetime limit on wrong attempts, after which the link is disabled. The server does not keep the key, so a lost link is replaced, not recovered.

The same share can be offered as a [SMART Health Link](https://hl7.org/fhir/uv/smart-health-cards-and-links/links-specification.html) carrying a FHIR summary, for systems that read that format. Expiry in that standard is only a hint to the reader, so the server's own check still decides.

### 3.6 Export and import

**Export** produces one archive with everything in the record:

```text
noemr-export/
  manifest.json        format, schema and ontology versions; SHA-256 of every file
  patient.jsonl        the person; identifiers.jsonl their phone numbers and other identifiers
  facts.jsonl          every version of every fact, superseded ones included
  links.jsonl          links and retractions
  reviews.jsonl        confirmations and rejections
  documents/           the original files, unchanged
  documents.jsonl      sender, type, received time
  extractions.jsonl    each model run or structured write, with the model's output
  grants.jsonl         who had access; grant-revocations.jsonl when it ended
  access-log.jsonl     who read what
  summary.html         a readable copy that opens in any browser
```

The exact layout is in `docs/data-model/EXPORT.md`.

The format is public and versioned, so another project can read it without NoEMR code. The owner can encrypt the archive with a passphrase. Share secrets and sign-in tokens are never exported.

**Import** restores the archive on any NoEMR host under new keys. Facts keep their IDs, sources and history. Old grants arrive as history only: nobody gains access on the new host until the owner grants it again.

The contract is a round trip: export, import into an empty host, export again, and the clinical content must match exactly.

**Other formats** serve other readers. They are views of the record and cannot carry all of it:

| Format | For |
|---|---|
| FHIR R4 patient summary | Hospitals, exchanges and other health apps |
| ICD-11, ATC and LOINC codes | Reporting, where a mapping has been verified |
| HTML | People |

### 3.7 Deletion

**Delete the record.** The owner signs in again and confirms. The record locks at once: all grants and shares stop. After a short cancellation window, NoEMR permanently deletes documents, facts, links, reviews, grants, logs, identifiers and keys. The client offers an export first.

**Remove one document.** A person may upload the wrong file or someone else's result. Removing a document erases the original, the facts that came only from it, and their links. A tombstone keeps the ID and time, with no content. Shares that include it are ended.

Removal is the one exception to append-only history. It runs under a separate privileged role, so ordinary code paths still cannot change or delete facts.

**What deletion cannot reach.** Copies that people exported, saved or printed are out of reach. Backups expire on a schedule that the host must publish.

**Provider records differ.** A provider may have a legal duty to keep them. Erasing one patient there is an operator action, and a legal hold blocks it until the retention period ends.

## 4. Getting data in

Anything clinical can enter, and everything becomes the same kind of fact.

```mermaid
flowchart LR
    A[Photo, PDF, voice, text] --> H{Known sender?}
    H -- unknown --> W[Held for the owner]
    W -- accepted --> X
    H -- known --> X[Extraction]
    X --> E[Envelope check]
    F[FHIR, HL7, Apple Health] --> M[Mapping in code, tags by model]
    M --> E
    S[Structured facts from an app or agent] --> E
    E --> R[(Facts, links, source)]
```

### 4.1 Senders and the inbox

**A record comes first.** Every item is sent to a named record, which decides whose keys encrypt it and who can see it. NoEMR refuses data for a person who has no record and never creates one automatically. The owner need not have signed in yet: a [custodian](#32-people-and-roles) can start the record and add to it.

Every item carries a sender label: `owner`, `verified` or `unknown`. `owner` covers the owner and anyone they allow to add. `verified` is a sender the host has checked, such as a laboratory with its own key.

Items from an unknown sender are held in the inbox. They are stored encrypted, and are not read by a model or added to the record until the owner accepts them. This keeps strangers from writing into a record or running up model costs.

**Wrong-person check.** If the name on a document does not match the record, the item is held and the sender is asked who it is for. NoEMR never moves it to another record by itself.

### 4.2 Extraction

1. The original file is encrypted and stored first.
2. A classifier picks the document type, and a prompt for that type asks the model for facts as JSON.
3. Code validates every fact against the [envelope](#52-the-envelope) and the ontology. The model never converts units or fills in a missing field.
4. Facts and links are stored in one transaction with the model, prompt, pipeline and ontology versions that produced them.
5. NoEMR builds a plain-text summary of what it read and what was unclear.

A document may contain text aimed at an AI, by accident or on purpose. Extraction therefore runs with no tools and no access to other records, and its output is accepted only as facts that pass validation.

The model sits behind an interface, so a host can choose a provider or run its own. Voice needs a provider that accepts audio.

### 4.3 Structured sources

FHIR bundles, HL7 messages and Apple Health exports are mapped by code. Code reads every fact: its type, the source's wording, polarity, status, dates, doses, values and any codes the source gave. A model may then add tags from the ontology, so the facts can be found by meaning; it sees only the facts' wording, and code ignores any type or polarity tag it returns. If tagging fails, nothing is stored, since the safety checks for high-alert medications read the drug-class tags. The original file is kept as the source, just like a photo. Data from an upstream system also records what date it was current as of.

Structured writes are held to a stricter rule than documents: an invalid fact is refused, because the caller can supply what is missing.

### 4.4 Review

A person can confirm, correct or reject any fact. Each decision is appended as a `fact_review` with who decided and when. A rejected fact leaves the current view but stays in the history beside its source.

Corrections belong to the record. They are not used to train models or improve NoEMR unless the owner separately agrees, and that agreement can be withdrawn.

## 5. The fact model

An allergy, a lab result, a diagnosis and a prescription are all a **fact**. One shape means one way to store, query, share and export.

### 5.1 An example

```json
{
  "fact_type": "FACT_LAB",
  "raw_name": "Sr. Creatinine 1.5 mg/dL",
  "assertion": "present",
  "subject": "patient",
  "quantity": {"value": 1.5, "unit": "mg/dL", "value_normalized": 132.63, "unit_normalized": "umol/L"},
  "tags": ["FACT_LAB", "LAB_RENAL_FUNCTION", "ORGAN_RENAL"],
  "ts": "2026-09-01T00:00:00Z",
  "ts_source": "stated",
  "confidence": 0.97,
  "source_id": "..."
}
```

### 5.2 The envelope

The type-specific `data` is free-form JSON. The envelope around it is enforced in code and again by database constraints.

| Part | Rule |
|---|---|
| **Original wording** (`raw_name`, `source_id`) | The source's own words in any language, and a pointer to the stored original |
| **Polarity** (`assertion`) | `present`, `absent`, `possible` or `unknown`. Never defaulted: a finding without it is rejected, so "no chest pain" cannot become chest pain. Measurements are exempt |
| **Subject** | `patient` or `family`. Family history never enters the person's own current state |
| **Status** | For medications, conditions and allergies, such as `active` or `stopped` |
| **Time** (`ts`, `ts_source`, `created_at`) | When it was true, where that date came from (`stated`, `document` or `received`), and when it was recorded. An old lab slip photographed today does not look current |
| **Quantity** | Value and unit as written, plus a value normalized by a fixed table in code. An unknown unit is never guessed |
| **Provenance** | Who or what wrote it, with which versions, and how confident it was |

### 5.3 History and current state

A fact is an observation: what a source said about a point in time. Facts are never updated. A correction is a new fact that points to the one it replaces, and links follow it. Database permissions and a trigger enforce this.

"Current" is computed, not stored. Current medications, active conditions and allergies are views over the latest observations, so nothing goes stale when a drug is stopped.

An append-only log also suits phones and poor connections. Writes carry idempotency keys, so a client can queue them offline and send them later. If two offline clients correct the same fact, both versions are kept and a person decides.

### 5.4 Safety-critical facts

Some facts get stricter checks, because an error can hurt someone:

- allergies need an allergen and a reaction, where "unknown" is a valid answer;
- high-alert medications, such as anticoagulants, insulin and opioids, need a name and a dose, or a statement that the dose is unknown;
- kidney and other safety labs need a numeric value and a recognized unit;
- pregnancy status needs a date, because it expires.

When a document's fact fails, it is stored with `needs_review` and a reason. Dropping it could lose the only copy of a handwritten allergy, and trusting it could be worse.

## 6. Ontology and graph

The fact model gives data its shape. Two more layers make it useful:

| Layer | Question it answers | In NoEMR |
|---|---|---|
| Fact model | What does every entry look like? | One envelope ([§5](#5-the-fact-model)) |
| Tag ontology | What does it mean? | About 1,040 tags on 14 axes, with broader and narrower terms |
| Patient graph | How does it connect? | The person's facts, joined by 11 types of link |

**Tags find meaning across languages.** "CKD stage 3" is tagged `COND_CKD_STAGE3`, which sits under `ORGAN_RENAL`. A search for `ORGAN_RENAL` finds it whether it was written in English, Hindi or Swahili. Tags are checked on entry, and unknown ones are dropped and counted.

**Links tell the story.** Link types and the facts they may join come from the ontology. A link records what a source says, or what a named person or app added. The platform does not infer one from medical knowledge:

```text
Metformin ── indicated_for ──▶ Diabetes
Metformin ── caution_due_to ─▶ eGFR 35
CKD ──────── manifested_by ──▶ eGFR 35
```

**It is small on purpose.** The ontology is a taxonomy with typed relations, not a formal ontology with axioms and a reasoner. It has to be small enough for people to review and to fit in a model's prompt. A broader tag means "also find this under", not strictly "is a kind of".

**Codes map outward.** Tags can map to ICD-11, ATC and LOINC, and drugs are identified by international nonproprietary name. A fact keeps any code its source printed, including SNOMED CT or RxNorm. Each mapping has a `verified` flag, and unverified mappings must not be used for reporting.

**Facts stand without it.** A missing or wrong tag or link never removes a fact, and every fact can be read with its source alone.

**It is versioned.** Each fact records the ontology version it was tagged under, so facts can be re-tagged later without reading the document again.

## 7. Interfaces

The HTTP API is the contract. The CLI and SDKs are thin layers over it, and MCP gives agents the same record under the same rules.

### 7.1 HTTP API

The API is described in OpenAPI. Every route that touches a record names it, as `/patients/{id}/...`, so the grant can be checked before anything is looked up. Routes under `/v1/patients/{id}`:

| Area | Routes |
|---|---|
| Documents | `POST` `GET /documents` · `GET /documents/{doc}` · `GET /documents/{doc}/content` · `DELETE /documents/{doc}` |
| Facts | `POST` `GET /facts` · `POST /facts/{fact}/corrections` · `POST /facts/{fact}/reviews` |
| Graph | `GET /facts/{fact}/related` · `POST /links` · `POST /links/{link}/retraction` |
| Views | `GET /summary` · `GET /timeline` · `GET /visit-summary` |
| Inbox | `GET /inbox` · `POST /inbox/{item}/acceptance` (to decline, remove the document) |
| Grants | `GET` `POST /grants` · `POST /grants/{grant}/revocation` · `POST /claim/invitations` · `POST /claim` · `POST /claim/confirmation` |
| Shares | `GET` `POST /shares` · `POST /shares/{share}/revocation` |
| Access log | `GET /access-log` |
| Leaving | `POST /exports` · `GET /exports/{export}` · `POST` `DELETE /deletion` |

Outside a record: `GET /me` returns the signed-in principal, `GET /patients` lists the records the caller can open, `POST /patients` starts one, `POST /imports` restores one from an export, `GET /tags` searches the ontology, and `POST /shares/{share}/open` opens a share link, which carries its own authority.

Uploads and fact writes accept an `Idempotency-Key`. A mistyped filter is an error, so a caller never receives the wrong part of a record without knowing. Operator routes for organizations, system keys and webhooks are separate, under `/v1/admin`.

### 7.2 MCP

Any assistant that speaks the Model Context Protocol can use a record the owner has granted it.

| Read | Write |
|---|---|
| `get_patient_summary` | `add_document` |
| `get_facts` | `record_fact` |
| `get_related_facts` | `correct_fact` |
| `get_timeline` | `link_facts` |
| `get_source` | `retract_link` |
| `list_tags` | |

- **Sign-in.** Over HTTP, the server follows the [MCP authorization specification](https://modelcontextprotocol.io/specification/latest/basic/authorization.md): the owner signs in, chooses a scope and an end date, and the assistant receives an `app` grant. Local use over stdio takes credentials from the environment.
- **Answers can be checked.** Every fact returned carries its source, polarity, date and review state. Clients should drop any statement that does not point to a fact.
- **Quoted text is marked.** Wording from a document is returned as quoted data, so an assistant is told not to treat it as an instruction.
- **No ownership tools.** Granting, sharing, exporting and deleting are not available over MCP. A hostile document could trick an assistant, and must not be able to open or erase a record. Those actions need the person.

### 7.3 Command line, SDKs and events

The **command line** covers everything a person can do with their record, ownership actions included. Apart from starting the platform, it uses only the public API, so it also shows that the API is complete.

Client libraries are for **Go, Python and TypeScript**. The Python and TypeScript ones are generated from the OpenAPI file.

Changes are announced as events: a document processed, facts recorded or corrected, links changed, an item held, a grant or share created, opened or ended. Events arrive as signed webhooks or from a queue, and carry IDs only. A receiver fetches the content with its own access, so an event never leaks a record. Delivery is at least once, so receivers deduplicate by `event_id`.

## 8. Architecture

### 8.1 Components

```mermaid
flowchart TB
    subgraph clients [Clients]
        C1[CLI and SDKs]
        C2[AI assistants]
        C3[Apps and feeds]
        C4[Share link in a browser]
    end
    subgraph platform [NoEMR]
        I[HTTP API and MCP]
        G[Access: principals, grants, access log]
        subgraph core [Record core]
            N[Inbox] --> P[Processor] --> V[Envelope and ontology checks] --> D[(Facts, links, reviews)]
            D --> O[Summary, shares, export, deletion]
        end
        W[Dispatcher: events and webhooks]
    end
    subgraph parts [Replaceable parts]
        Q[Queue] ~~~ S[Document storage] ~~~ K[Key service] ~~~ A[AI model]
    end
    clients --> I --> G --> core
    core --> W
    core --> parts
```

| Component | Job |
|---|---|
| `api` | HTTP API, grants, shares, export and deletion |
| `mcp-server` | The same record for agents |
| `processor` | Turns documents into validated facts |
| `dispatcher` | Publishes events and delivers webhooks |
| `migrate` | Database schema and ontology seed |

They ship as separate programs that can run together on one machine or scale apart. PostgreSQL holds facts, grants and logs.

**The platform does not know its clients.** It has no notion of a chat, a channel or a particular app. Every client uses the same public interfaces, and none has a private way in.

### 8.2 Replaceable parts

Each part that depends on where NoEMR runs is an interface with a tested contract:

| Part | Included | Replace with |
|---|---|---|
| Queue | PostgreSQL by default, Kafka optional | A managed queue |
| Document storage | Local disk, Amazon S3 or S3-compatible storage, Google Cloud Storage | Another object store |
| Key service | Local key, AWS KMS, Google Cloud KMS | Another KMS or an HSM |
| AI model | Claude, or any OpenAI-compatible server | A self-hosted model, with Ollama or vLLM |

### 8.3 Hosting

The same code runs in every setting:

| Setting | Who runs it |
|---|---|
| Laptop or home server | The person |
| Shared host | A family member, community group or service holding many separate personal records |
| Dedicated deployment | A provider or government, on infrastructure and in a region it controls |

No host is special, and [export and import](#36-export-and-import) move a record between them. Personal records and provider records should run in separate deployments, so that a provider never controls a person's own record.

The platform runs in containers, on one machine or on a managed container service such as Cloud Run or ECS. Every setting needs the same basics: database upgrades, health checks, private networking between parts, and a backup restore that has been tested.

## 9. Security and encryption

### 9.1 Isolation

Every row carries its record's `tenant_id` under a row-level security policy that applies to each transaction. A query that forgets its filter still sees one record only. Ciphertext is bound to its record, so data copied into another record cannot be decrypted. Lookup indexes use a separate key per record, so the same phone number in two records cannot be matched.

### 9.2 What is encrypted

Each record has its own data keys, wrapped by a key-encryption key.

| Data | Protection beyond database and disk encryption |
|---|---|
| Original documents, identifiers, model output, inbox items | The record's own keys |
| Facts | The original wording and details are encrypted under the record's own keys. Tags, dates and numbers stay searchable, under row-level security |
| Share copies | A key that only the link holds |
| Exports | An optional passphrase chosen by the owner |

Every record works this way, so there is one way to search and one to test. Names, phone numbers and other identifiers are kept out of facts. The searchable part is still sensitive: tags and dates can reveal a condition, and rare ones can identify someone. Hosts must encrypt the database and its backups as well.

### 9.3 Who holds the key

The host holds the keys, in a key service kept apart from the database. A person who loses a phone or password recovers access through their sign-in provider, and their record is safe.

NoEMR does not offer keys that only the owner holds. Losing such a key would mean losing a health history, and any recovery method strong enough to prevent that is also a way in. Someone who wants to hold the key can run their own host and move their record there.

The honest claim is therefore: "You decide who sees it. It is encrypted, and your host holds the keys." NoEMR does not say "only you can open it".

### 9.4 Main threats

| Threat | Defense |
|---|---|
| A shared link is forwarded or leaked | Expiry, passcode, ending, and a fixed copy instead of the live record |
| A helper misuses access | Limited roles, no passing on of access, a log the owner reads |
| A stranger sends false or hostile documents | Inbox hold, extraction without tools, quoted text marked, no ownership tools over MCP |
| A stolen database or backup | Per-record keys kept outside the database |
| A compromised server | Short key caching, and one key set per record. A running server can still read what it unlocks, so the choice of host matters |
| Clinical data in logs or events | Logs and events carry IDs, counts and timings only |

## 10. Measuring quality

A record that is confidently wrong is worse than paper. Quality is measured, published and used to block releases.

**Extraction.** The evaluation set holds documents with known answers, and runs on every change to a model, prompt or ontology.

- **Silent errors** come first: a drug, dose, allergy, polarity, lab value or unit that is wrong, missing or invented, with no review flag.
- Items missed, details attached to the wrong item, and wrong dates are reported separately.
- The set includes messy handwriting, long reports, several languages, and hostile documents.
- A public set is made only of synthetic documents. A second set stays hidden from prompt authors, so results cannot be tuned to it.
- Results state how many cases they rest on. No silent errors in 300 dose and allergy lines still only suggests a true rate below about 1%.

**Is the record worth having?** A capable AI with a folder of PDFs is the honest baseline. The same model answers the same questions from a plain folder, from a folder plus its own notes, and from NoEMR over MCP. The benchmark counts wrong, unsourced and missed answers, including after corrections and in later sessions. It also runs with tags off and with links off, and either one is cut back if it does not improve answers. The documents, questions and results are public.

**Ownership is tested like any feature:**

- ended access is refused on every interface;
- an expired share cannot be opened;
- every read appears in the log;
- export and import match exactly;
- nothing of a deleted record remains in the live system.


## 11. Safety and limits

- **Not a medical device, and not advice.** NoEMR stores, finds and explains what sources say. It does not diagnose, recommend treatment or rank options.
- **No clinical rules in the platform.** Drug interactions, contraindications, risk scores and treatment guidance need specialist knowledge that must be kept current. Apps bring that knowledge, and are responsible for it. NoEMR gives them clean, sourced facts to work from. Its own checks ask only whether a fact is complete and readable, never whether a treatment is right. App builders should check device rules early: US [FDA guidance](https://www.fda.gov/media/109618/download) says software that supports or recommends care to patients or caregivers is a device.
- **AI extraction makes mistakes.** Negation, left and right, dose units and dates are known weak points. The envelope and review flags contain these errors but do not eliminate them. Check important facts against the source.
- **Identity is exact match only.** NoEMR does not guess that two records belong to the same person.
- **Hosts carry legal duties.** Privacy, breach notice, data residency and device rules differ by country. Whoever runs NoEMR for others must meet them, including the terms with their AI provider. The access log can list which records and readers a breach touched. This document is not legal advice.

## 12. What you can build

The engine is general. The person's control over the record stays the same whatever is built on it.

| Possibility | How it uses NoEMR |
|---|---|
| **A personal or family health record** | Records and grants for each person, on any device |
| **A visit companion** | Prepares questions, then shares a one-page summary by QR code |
| **An AI agent that knows your history** | Reads over MCP with an expiring grant, and cites every fact |
| **A second-opinion pack** | A share with only the relevant summary and its sources |
| **A messaging or phone intake** | Photos in, a plain-text summary back |
| **A lab or pharmacy feed** | Structured results go straight into the person's record, with their permission |
| **A medication safety app** | Reads the medicine list under a grant, applies its own licensed drug data, and can write a finding back under its own name |
| **A travel or emergency summary** | A short, current record in a standard format |
| **A community or low-connectivity clinic record** | Paper and local languages in, with codes only when asked for |
| **Research a person chooses to join** | A limited grant that they can end, with a log of what was read |

## 13. Contract and versions

The public contract is the HTTP API, the MCP tools, events, the fact envelope and the export format. Other people's records and clients depend on it, so:

- the envelope, ontology and export format each carry a version, and every fact and export records the versions it was made with;
- a newer host can always import an older export;
- events may gain new types and fields, and receivers ignore what they do not know;
- a breaking change gets a new version, never a silent change of meaning.

A conformance kit lets any implementation check itself against the contract. No feature described here is locked or needs a license key.
