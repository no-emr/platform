# Building an app on NoEMR

An app keeps its own screens, conversations and business logic. The record
lives in NoEMR, and the app reaches it through the API or the MCP server. This
page covers who the app is to NoEMR, how people sign in, and the common
shapes an app takes. [API.md](api/API.md) is the reference for every route;
[SIGN_IN.md](deploy/SIGN_IN.md) has the provider settings.

## Three credentials

| Credential | Looks like | Who holds it | What it can do |
|---|---|---|---|
| Operator token | 64 hex characters; its SHA-256 is in `ADMIN_TOKENS` | Whoever runs the deployment | `/v1/admin/*` only: create organizations, their system keys and webhooks, rotate keys |
| System key | `nmr_…` | A backend of one organization | Reach that organization's records through its scopes (`read`, `ingest`, `write`, `clinician`) |
| Sign-in token | A JWT from an OpenID Connect issuer the host lists | A person, or an app acting as itself | Reach the records the caller holds a grant to |

Keep the operator token and every system key on a server, in a secret
manager. Never ship one inside a mobile app, a web page or a chat bot's
client. Sign-in tokens are the only credential a device should hold.

## Records, people and grants

A **record** is an organization (a tenant): the unit of isolation,
encryption, grants, export and deletion. A personal record is an
organization of type `individual` that holds one patient, the owner. A
clinic is an organization with many patients.

A **principal** is a caller with a sign-in token: NoEMR stores the token's
issuer and subject (`iss`, `sub`) and never the token. The first request
with a new token creates the principal; `GET /v1/me` returns its ID. A
principal reaches a record only through a grant:

| Role | Read | Add and correct | Grant, share, export, delete |
|---|---|---|---|
| `owner`, `custodian` | Yes | Yes | Yes |
| `caregiver` | Yes | Yes | No |
| `viewer` | Yes | No | No |
| `app` | Yes | If `can_write` | No |

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/signin-flow-dark.svg">
  <img alt="How a sign-in token reaches a record. The app gets an ID token from the sign-in provider and sends it to NoEMR. NoEMR verifies the token or answers 401, maps issuer and subject to a principal, looks up an active grant that allows the action or answers 404 or 403, writes the access log entry for reads, and runs the request as noemr_app with the grant's organization set, so row-level security applies." src="assets/signin-flow-light.svg" width="100%">
</picture>

Each request is decided on its own: the token is checked, the principal
found, and a grant to the record the route names must allow the action.
Nothing from the token is kept but its issuer and subject.

A **system key** is never a principal. It can add documents and facts and
read its organization's records, but it never grants, shares, claims,
exports, reads the access log or deletes. Those ownership actions need the
owner or custodian, signed in.

## Sign-in on Google Cloud and AWS

NoEMR checks tokens; it runs no accounts or passwords. Pick an issuer, set it
on the deployment, and have the app send `Authorization: Bearer <token>`.
The token must carry the audience you configure (`aud`), so the token to
send is usually the **ID token**.

| Provider | Good for | `oidc_issuers` | Send |
|---|---|---|---|
| Google sign-in (an OAuth client ID) | Staff with Google accounts | `https://accounts.google.com\|<client-id>.apps.googleusercontent.com` | The ID token; Google access tokens are not JWTs |
| Identity Platform (Firebase Authentication) on Google Cloud | Patients: email, email link, phone, Google, Apple and others | `https://securetoken.google.com/<project-id>\|<project-id>` | The Firebase ID token (`getIdToken()`) |
| Amazon Cognito user pool | Patients or staff on AWS | `https://cognito-idp.<region>.amazonaws.com/<user-pool-id>\|<app-client-id>` | The ID token; Cognito access tokens carry `client_id`, not `aud` |
| Auth0, Keycloak, Microsoft Entra ID | Either | See [SIGN_IN.md](deploy/SIGN_IN.md) | As described there |

### Setting up the provider

Three things are in place before anyone signs in: the provider, the
deployment's issuer list, and the database roles and tables, which every
deploy sets up before the services change. No person, record or grant is
created in advance.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/signin-setup-dark.svg">
  <img alt="What is in place before the first sign-in. A, the sign-in provider, once per project: on Google Cloud, Identity Platform with sign-in methods, a restricted browser API key, the app's domains, and a service account for a backend that signs in as itself; on AWS, a Cognito user pool, domain and app client. B, the deployment: oidc_issuers becomes NOEMR_OIDC_ISSUERS on the API and MCP server, one audience per issuer; at start they fetch each issuer's discovery document and keys and stop if one is unreachable. C, PostgreSQL, on every deploy: the noemr_app and noemr_eraser roles, created by the setup step on Cloud SQL and RDS and by the migrations on Compose; the migrations create principal, access_grant, grant_revocation and access_log with row-level security. Nothing about people is created in advance. At the first sign-in the principal is created, starting a record creates the organization, patient and owner grant, and the owner then grants others." src="assets/signin-setup-light.svg" width="100%">
</picture>

**Google Cloud, Identity Platform** (in the deployment's project, as an
Owner):

```sh
P=<project-id>
gcloud services enable identitytoolkit.googleapis.com apikeys.googleapis.com --project $P
TOKEN=$(gcloud auth print-access-token)
curl -X POST -H "Authorization: Bearer $TOKEN" -H "x-goog-user-project: $P" \
  "https://identitytoolkit.googleapis.com/v2/projects/$P/identityPlatform:initializeAuth" -d '{}'
# Email and password sign-in; add phone, Google or Apple in the console the same way
curl -X PATCH -H "Authorization: Bearer $TOKEN" -H "x-goog-user-project: $P" -H 'Content-Type: application/json' \
  "https://identitytoolkit.googleapis.com/admin/v2/projects/$P/config?updateMask=signIn.email" \
  -d '{"signIn":{"email":{"enabled":true,"passwordRequired":true}}}'
# The browser API key the app's Firebase SDK uses (not a secret, but restrict it)
gcloud services api-keys create --project $P --display-name=noemr-signin \
  --api-target=service=identitytoolkit.googleapis.com --api-target=service=securetoken.googleapis.com
```

Then add the app's domain to the authorized domains (Identity Platform,
Settings) and set `oidc_issuers` to
`https://securetoken.google.com/<project-id>|<project-id>`. A backend that
signs in as itself (a chat channel, below) gets its own service account:
`gcloud iam service-accounts create chat-bot --project $P`, and the entry
`https://accounts.google.com|<api_url>`.

**AWS, Amazon Cognito:**

```sh
POOL=$(aws cognito-idp create-user-pool --pool-name noemr --username-attributes email \
  --auto-verified-attributes email --query UserPool.Id --output text)
aws cognito-idp create-user-pool-domain --user-pool-id $POOL --domain <unique-prefix>
aws cognito-idp create-user-pool-client --user-pool-id $POOL --client-name noemr-app --no-generate-secret \
  --allowed-o-auth-flows-user-pool-client --allowed-o-auth-flows code --allowed-o-auth-scopes openid email \
  --callback-urls https://app.example.org/callback --supported-identity-providers COGNITO \
  --query UserPoolClient.ClientId --output text
```

Set `oidc_issuers` to
`https://cognito-idp.<region>.amazonaws.com/<pool-id>|<client-id>` and send
the ID token. A backend that signs in as itself needs an issuer whose
client-credentials tokens carry `aud` (Auth0, Keycloak, Entra ID), since
Cognito's do not.

### Setting it on the deployment

Set the value and deploy again:

| Deployment | Where |
|---|---|
| Cloud Run | `oidc_issuers` in `deploy/cloudrun/terraform.tfvars`, then `./deploy.sh` |
| ECS | `oidc_issuers` in `deploy/ecs/terraform.tfvars`, then `./deploy.sh` |
| Compose | `NOEMR_OIDC_ISSUERS` in `deploy/compose/.env`, then `docker compose up -d` |

Several issuers are separated by commas. Each issuer takes **one audience**:
list an issuer once. A second entry for the same issuer replaces the first.

ID tokens last about an hour; refresh them with the provider's SDK.
Deleting a record or a document needs a recent sign-in (`auth_time`, or
`iat`, within 10 minutes), so send the person through sign-in again before
asking NoEMR to delete.

## Shapes of apps

### A patient app (mobile or web)

The person owns their record; the app signs them in and acts with their
token.

1. Sign in with the provider's SDK and get an ID token.
2. `POST /v1/patients` with `{"role": "owner"}` starts the person's
   personal record (one per person). `GET /v1/patients` lists the records
   the person holds a grant to.
3. `POST /v1/patients/{id}/documents` uploads a photo, a PDF or a note. The
   API seals the file, stores it and starts processing; `GET
   /v1/patients/{id}/documents/{source_id}` shows its status.
4. Read with `/facts`, `/timeline`, `/summary` or `/fhir`.
5. The owner grants a caregiver (`POST /v1/patients/{id}/grants` with the
   caregiver's principal ID from their own `GET /v1/me`), makes a share
   link, exports, or deletes.

### A clinic or lab backend

An organization's system pushes documents into its own organization. It
holds a system key, created by the operator:

```sh
curl -X POST "$API/v1/admin/tenants" -H "Authorization: Bearer $OPERATOR_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"name":"Example Clinic","org_type":"clinic","api_key":{"label":"intake","scopes":["ingest","read"]}}'
```

With that key, `POST /v1/patients` with identifiers (`phone` in E.164,
`email`, `mrn`, `external`) finds or creates the patient, and
`POST /v1/patients/{id}/documents` uploads. Give each integration its own
key (`POST /v1/admin/tenants/{id}/api-keys`) so one can be revoked alone.
Webhooks (`/v1/admin/tenants/{id}/webhooks`) tell the backend when
extraction finishes. [examples/folder-intake](../examples/folder-intake)
is a small one.

### A chat channel, such as WhatsApp

WhatsApp verifies the sender's phone number, but the person has no NoEMR
sign-in inside the chat. Which credential the chat backend uses depends on
whose record it is.

**The clinic's record (the clinic's patients).** The backend holds the
clinic's system key, finds the patient by the sender's phone number
(`{"kind": "phone", "value": "+15551234567"}`) and uploads what they send.
This is the simplest shape and needs no sign-in.

**The person's own record.** Two separate sign-ins take part, and a grant
connects them:

| | Who | Signs in with | Token says |
|---|---|---|---|
| The person | The record's owner | Their provider (Identity Platform, Cognito, ...) | "I am this person" |
| The backend | The chat service itself | Its own credential (a service account, a client) | "I am this app" |

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/app-grant-dark.svg">
  <img alt="Two sign-ins, one grant. The person and the chat backend sign in separately and are two principals in NoEMR. The owner grants the backend's principal the app role on their record; the backend then reads and adds, logged under the grant, while granting, sharing, exporting and deleting answer 403, and after revoke or expiry it gets 404. The backend maps chat numbers to records itself, through a one-time link." src="assets/app-grant-light.svg" width="100%">
</picture>

The two are not tied together anywhere else. The person's provider has
never heard of the backend, the backend's token names no person, and on its
own it reaches nothing: every record answers 404. The only link is the grant
the owner creates, one row in NoEMR that is checked on every request:

```
Person (their token)  --> POST /v1/patients/{id}/grants
                          {principal_id: <backend>, role: app, can_write, expires_at}
Backend (its token)   --> read and add to that record      allowed, logged under the grant
                      --> grant, share, export, delete     403
Person                --> revoke the grant                 the backend gets 404 again
```

Setting it up:

1. **The backend gets a token for itself.** An OAuth client-credentials
   token works when it carries the audience NoEMR checks. On Cloud Run, the
   backend's service account fetches a Google ID token for a chosen
   audience from the metadata server, with no secret to store. Its issuer
   is `https://accounts.google.com`, so use one audience for every Google
   entry, since an issuer is listed once: for example
   `https://accounts.google.com|<api_url>`. Cognito client-credentials
   tokens have no `aud` and are not accepted; on AWS use an issuer that puts
   the audience in them (Auth0, Keycloak, Entra ID).
2. **The backend learns its principal ID** with `GET /v1/me`, once.
3. **The person grants it access.** Signed in on a web page the chat sends
   them to, the owner grants that principal the `app` role on their record,
   with `can_write` to add documents and an `expires_at` (required for app
   grants).
4. **The backend works with its own token.** `GET /v1/patients` lists the
   records it holds grants to; it reads and uploads to them. Every read is in
   the record's access log under the app's grant.
5. **Ownership stays with the person.** Sharing, granting, exporting,
   deleting and revoking need the owner signed in: the chat sends a link for
   them. An app grant cannot do them, and the grant list always shows every
   app that can get in.

Trying it from a terminal, on Cloud Run with Identity Platform (synthetic
data only):

```sh
API=<api_url>
# The person: an Identity Platform ID token (here, email and password)
PERSON=$(curl -s -X POST "https://identitytoolkit.googleapis.com/v1/accounts:signInWithPassword?key=$WEB_API_KEY" \
  -H 'Content-Type: application/json' -d '{"email":"alice.test@example.org","password":"...","returnSecureToken":true}' | jq -r .idToken)
PATIENT=$(curl -s -X POST "$API/v1/patients" -H "Authorization: Bearer $PERSON" \
  -H 'Content-Type: application/json' -d '{"role":"owner"}' | jq -r .patient_id)

# The backend: a Google ID token of its service account (on Cloud Run, from the
# metadata server; from a laptop, by impersonation)
BOT=$(gcloud auth print-identity-token --impersonate-service-account=chat-bot@<project>.iam.gserviceaccount.com --audiences="$API")
BOT_ID=$(curl -s "$API/v1/me" -H "Authorization: Bearer $BOT" | jq -r .principal_id)
curl -s "$API/v1/patients/$PATIENT/facts" -H "Authorization: Bearer $BOT"          # 404: no grant yet

# The grant, by the person
curl -s -X POST "$API/v1/patients/$PATIENT/grants" -H "Authorization: Bearer $PERSON" \
  -H 'Content-Type: application/json' \
  -d "{\"principal_id\":\"$BOT_ID\",\"role\":\"app\",\"can_write\":true,\"expires_at\":\"2030-01-01T00:00:00Z\"}"
curl -s "$API/v1/patients/$PATIENT/facts" -H "Authorization: Bearer $BOT"          # 200
curl -s "$API/v1/patients/$PATIENT/access-log" -H "Authorization: Bearer $PERSON"  # the bot's reads
```

Impersonating the service account from a laptop needs the Service Account
Token Creator role on it.

**Linking a chat number to a record.** NoEMR does not tell the backend which
record a message belongs to: the backend's token names no person, and
`GET /v1/patients` returns the granted records without phone numbers. The
backend keeps its own map from chat number to `patient_id`, and builds it in
step 3:

1. The backend sends a one-time link, with a short expiry, to that chat
   number only.
2. The person opens it, signs in and grants the backend access.
3. The web page tells the backend which record the link's number now
   belongs to (the `patient_id` of the grant).
4. Messages from that number then go to that record, until the grant ends.
   A 404 means the grant expired or was revoked: drop the mapping and send a
   new link.

The link must be single-use and reach only that number. Otherwise someone
could tie their own number to another person's record, or a record to the
wrong number.

Every user of the bot shares one principal, the bot's, and the grants decide
which records it reaches. Do not give each chat user a token that the
backend mints for them: whoever runs the backend could then act as any
owner, including for deletion.

### An agent over MCP

Point the agent at the MCP endpoint (`<mcp_url>`). The MCP server publishes
the host's issuers as OAuth protected resource metadata, so an MCP client
can sign the person in itself and then acts with that person's grants.
System tokens in `MCP_TOKENS` are for agents acting for an organization.
Ownership actions are not available over MCP. See
[TOOLS.md](mcp/TOOLS.md).

## Before you ship

- The operator token and system keys live on servers, in a secret manager.
- The app sends ID tokens with the audience NoEMR checks, over HTTPS.
- The app asks for a fresh sign-in before it deletes.
- Webhook receivers check the signature ([API.md](api/API.md#webhooks)).
- No clinical content in the app's logs, analytics or crash reports.
- Use synthetic data in development and demos.
