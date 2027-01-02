# Deploying NoEMR

Three ways to run the platform outside a laptop:

| | What it is | Use it for |
|---|---|---|
| [`cloudrun/`](cloudrun/) | Google Cloud managed services, billed by use: Cloud Run, Cloud SQL, Cloud KMS, Cloud Storage | A hosted deployment with nothing to run yourself |
| [`ecs/`](ecs/) | AWS managed services: ECS Fargate behind a load balancer, RDS, AWS KMS, S3 | A hosted deployment on AWS; always running, so a fixed monthly floor |
| [`compose/`](compose/) | Docker Compose on one host, Caddy for TLS, optionally PostgreSQL on the same host | A small clinic or a pilot on one server |

The development stack at the repository root (`docker-compose.yml`) is not
for production: it has fixed passwords, pgAdmin, a local sign-in issuer and
open webhooks.

## What every deployment needs

| | Setting | Notes |
|---|---|---|
| Database | `DATABASE_URL`, `DB_AUTH` | PostgreSQL 16. Services and migrations connect as one role that owns the tables; each tenant transaction runs as `noemr_app`, so row-level security applies. Use TLS (`sslmode=verify-full` or `require`). Sign in with a password in the URL, as the service account on Cloud SQL (`DB_AUTH=gcp-iam`), or as the task role on RDS (`DB_AUTH=aws-iam`). |
| Vault key | `VAULT_PROVIDER`, `VAULT_DEFAULT_KEK` | `local` with `VAULT_LOCAL_KEK`, or a key service: `gcpkms` or `awskms` ([ENCRYPTION.md §5](../docs/security/ENCRYPTION.md)). Back up a local key apart from the database: without it nothing encrypted can be read. |
| Originals | `STORAGE_BACKEND` | `file` (a volume), `gcs`, or `s3` (AWS or S3-compatible), with `STORAGE_BUCKET`. Objects are sealed by the vault before they are written. |
| Sign-in | `NOEMR_OIDC_ISSUERS` | Your OpenID Connect provider ([SIGN_IN.md](../docs/deploy/SIGN_IN.md)). |
| Operator token | `ADMIN_TOKENS` | SHA-256 hex of each token (`api hash-token <token>`), for `/v1/admin`. |
| Model | `AI_PRIMARY_PROVIDER` and its key | Claude, or any OpenAI-compatible server (`OPENAI_BASE_URL`). |
| HTTPS | | Share links open in a browser at `<API>/s/<id>#<key>`; the viewer decrypts with WebCrypto, which needs HTTPS. |

Any setting can be read from a file instead: set `<SETTING>_FILE` to its path.
A missing file leaves the setting unset. A file that exists but cannot be read
stops the service at start. Compose and Cloud Run mount every secret this
way, so no secret is in the environment. ECS reads Secrets Manager into the
environment when a task starts; the task definition holds only the ARNs.

### How sign-in reaches a record

Every deployment checks sign-in the same way. A token from a listed issuer
only identifies the caller; a grant in NoEMR decides which record it
reaches, on every request, and PostgreSQL's row-level security enforces it.
Before anyone signs in, three things are in place: the provider, the
issuer list (`oidc_issuers`), and the database roles and tables. Every
deploy creates those before the services change: on Cloud Run and ECS the
`db-setup` step makes the roles and `migrate` the tables; on Compose
`migrate` does both.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../docs/assets/signin-setup-dark.svg">
  <img alt="What is in place before the first sign-in. A, the sign-in provider, once per project: on Google Cloud, Identity Platform with sign-in methods, a restricted browser API key, the app's domains, and a service account for a backend that signs in as itself; on AWS, a Cognito user pool, domain and app client. B, the deployment: oidc_issuers becomes NOEMR_OIDC_ISSUERS on the API and MCP server, one audience per issuer; at start they fetch each issuer's discovery document and keys and stop if one is unreachable. C, PostgreSQL, on every deploy: the noemr_app and noemr_eraser roles, created by the setup step on Cloud SQL and RDS and by the migrations on Compose; the migrations create principal, access_grant, grant_revocation and access_log with row-level security. Nothing about people is created in advance. At the first sign-in the principal is created, starting a record creates the organization, patient and owner grant, and the owner then grants others." src="../docs/assets/signin-setup-light.svg" width="100%">
</picture>

Then, on every request:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../docs/assets/signin-flow-dark.svg">
  <img alt="How a sign-in token reaches a record. The app gets an ID token from the sign-in provider and sends it to NoEMR. NoEMR verifies the token or answers 401, maps issuer and subject to a principal, looks up an active grant that allows the action or answers 404 or 403, writes the access log entry for reads, and runs the request as noemr_app with the grant's organization set, so row-level security applies." src="../docs/assets/signin-flow-light.svg" width="100%">
</picture>

An app that acts for people, such as a chat backend, signs in as itself and
is granted access by each owner:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../docs/assets/app-grant-dark.svg">
  <img alt="Two sign-ins, one grant. The person and the chat backend sign in separately and are two principals in NoEMR. The owner grants the backend's principal the app role on their record; the backend then reads and adds, logged under the grant, while granting, sharing, exporting and deleting answer 403, and after revoke or expiry it gets 404. The backend maps chat numbers to records itself, through a one-time link." src="../docs/assets/app-grant-light.svg" width="100%">
</picture>

Which issuer to use, the setup on Google Cloud and AWS, and the common app
shapes are in [Building an app](../docs/build-an-app.md).

## Google Cloud: Cloud Run

```sh
cd deploy/cloudrun
cp terraform.tfvars.example terraform.tfvars   # project, region, sign-in, model
./deploy.sh
```

`deploy.sh` needs `terraform`, `docker` with buildx, `openssl` and `gcloud`,
signed in with `gcloud auth login` and `gcloud auth application-default login`
as someone who can create these resources (Owner, or Editor with IAM and
network admin). It:

1. creates the image registry and the two secrets;
2. fills the secrets that are empty: a new operator token, printed once (only
   its SHA-256 is stored), and the model API key, which it asks for;
3. builds the five images for linux/amd64 and pushes them to Artifact
   Registry, tagged with the git commit;
4. applies the Terraform. A new tag first runs the database setup job and
   the migration job, then changes the services.

Run it again to deploy a new version. `NOEMR_AUTO_APPROVE=1` applies
without asking. Keep the Terraform state safe (a GCS backend for a team): it
holds the database admin password.

### What runs

| Part | On | Scale | Billed |
|---|---|---|---|
| `api`, `mcp` | Cloud Run services, public on `*.run.app` (HTTPS) | 0 to `max_instances` | Per request |
| `processor`, `dispatcher` | Cloud Run services, private (IAM), drain mode | 0 to `max_instances` | Per request |
| Waking | Cloud Tasks queue | | Per task (the first million a month are free) |
| Schedule | Cloud Scheduler: a drain of each worker every minute | | Per job a month |
| `db-setup`, `migrate` | Cloud Run jobs, run by each deploy | | Per run |
| Database | Cloud SQL PostgreSQL 16, private IP, IAM sign-in, encrypted connections only, daily backups and point-in-time recovery | One instance (`db_high_availability` adds a standby) | **While it exists**: the floor of the monthly cost |
| Key | Cloud KMS, 90-day rotation, `prevent_destroy` | | Per key version and operation |
| Originals | Cloud Storage: no versioning, no soft delete | | Per GB stored |
| Secrets | Secret Manager: the operator token's hash, the model key, the admin password | | Per version and access |

Cloud SQL is the only part billed while nothing happens. `db_tier` sets its
size: `db-f1-micro` (the default) is the cheapest, a shared core with no SLA.
Use `db-g1-small` or a dedicated core (`db-custom-1-3840`) for real use.

**The workers scale to zero.** On Cloud Run an instance has CPU only while it
serves a request, so the processor and the dispatcher run in drain mode
(`NOEMR_WORKER_MODE=drain`). They serve `POST /drain`, which works until
nothing is ready and then answers. Three things call it:

- an upload wakes the processor. The API creates a Cloud Tasks task, at most
  one per worker every five seconds, scheduled at the end of those five
  seconds;
- processing a document, and any write through the API or MCP, wakes the
  dispatcher the same way, so events and webhooks go out at once;
- Cloud Scheduler calls each worker's `/drain` every minute. That picks up
  retries and webhook backoff that come due, deletion windows that end, and
  any wake that was lost.

Only the platform's service account may call the workers (Cloud Run
invoker). The API and the MCP server are public and check their callers
themselves: API keys, sign-in tokens, the operator token.

**The database** has a private IP only. The services reach it through a
subnet of the deployment's own VPC (Direct VPC egress); everything else goes
out directly. They sign in as the service account (`DB_AUTH=gcp-iam`), with
a short-lived token for each connection, over TLS, so no database password
is stored for them. The `db-setup` job signs in once per deploy as the admin
user, `noemr_owner`, and runs [`sql/service-role.sql`](sql/service-role.sql).
It creates the two roles the platform switches to and grants them to the
service account's database user, which then needs no superuser or
`CREATEROLE`. Running it again changes nothing.
[`scripts/test-db-roles.sh`](../scripts/test-db-roles.sh) runs the
integration tests as such a role over TLS, and CI runs it too.

Every instance of a service opens up to three connection pools of
`db_pool_size` (2) connections each. Keep the sum over the services of
`max_instances × 3 × db_pool_size`, plus a few for the migration, below
`db_max_connections` (50). The defaults come to about 40.

### Hosts and sign-in

The API is at `https://<name>-api-<project number>.<region>.run.app`, and the
MCP endpoint at `https://<name>-mcp-<project number>.<region>.run.app/mcp`
(`terraform output`). Set `oidc_issuers` to your OpenID Connect provider
([SIGN_IN.md](../docs/deploy/SIGN_IN.md); Identity Platform in the same
project is set up in [Building an app](../docs/build-an-app.md#setting-up-the-provider));
the MCP server's public URL is set for you. For your own domain, map it to the services with Cloud Run domain
mappings or a global external Application Load Balancer. The load balancer
adds a fixed monthly cost.

### Checking a deploy

```sh
curl https://<api_url>/health
gcloud run services logs read noemr-processor --region <region> --limit 20
gcloud run jobs executions list --job noemr-migrate --region <region>
```

## AWS: ECS Fargate

```sh
cd deploy/ecs
cp terraform.tfvars.example terraform.tfvars   # region, the two hosts, sign-in, model
./deploy.sh
```

`deploy.sh` needs `terraform`, `docker` with buildx, `openssl` and the `aws`
CLI, signed in (`aws sso login`, or any credentials) as someone who can
create these resources. It works like the Cloud Run one: it creates the
image repositories and the two secrets, fills the empty secrets (the
operator token is printed once; the model key is asked for), builds the five
images for linux/arm64 and pushes them to ECR, then applies the Terraform.
A new tag first runs the database setup task and the migration task
([`run-task.sh`](ecs/run-task.sh) waits for each and fails the apply if one
fails), then changes the services. `NOEMR_AUTO_APPROVE=1` applies without
asking. Keep the Terraform state safe (an S3 backend for a team).

This deployment has not been run in a live AWS account yet. CI validates it
and plans it against LocalStack ([`check-deploy.sh`](../scripts/check-deploy.sh)),
with and without a Route 53 zone, NAT and Multi-AZ; a plan cannot check
what only AWS decides at apply time (quotas, RDS versions, IAM propagation).

The API and the MCP server need a host name each (`api_host`, `mcp_host`).
With `route53_zone_id`, Terraform requests the certificate, validates it and
creates the two records. Without it, set `certificate_arn` to an ACM
certificate for both hosts and point them at the `alb_dns_name` output.
Set `oidc_issuers` to your OpenID Connect provider: a Cognito user pool is
set up in [Building an app](../docs/build-an-app.md#setting-up-the-provider)
(send the ID token; Cognito access tokens have no audience).

### What runs

| Part | On | Scale |
|---|---|---|
| `api`, `mcp` | Fargate services (ARM) behind one Application Load Balancer: HTTPS only (TLS 1.2 and 1.3), one host each, HTTP redirected | `tasks.<svc>.min` to `max`, on CPU |
| `processor`, `dispatcher` | Fargate services in their usual loop (`poll` mode); no inbound traffic | `tasks.<svc>.min` |
| `db-setup`, `migrate` | One-off Fargate tasks, run by each deploy | |
| Database | RDS PostgreSQL 16 in private subnets, IAM sign-in, TLS required, encrypted storage, 7 days of backups, a final snapshot on delete | One instance (`db_multi_az` adds a standby) |
| Key | AWS KMS, 90-day rotation, `prevent_destroy` | |
| Originals | S3: unversioned, public access blocked, TLS only | |
| Secrets | Secrets Manager: the operator token's hash, the model key; RDS keeps the admin password in its own secret | |
| Logs | CloudWatch, `log_retention_days` (30) | |

**Nothing scales to zero here.** A Fargate service behind a load balancer
keeps at least one task, and the workers run all the time, so there is
nothing to wake: the drain mode and Cloud Tasks are Cloud Run only. With the
defaults, expect a floor of roughly $80 to $100 a month in us-east-1 before
any traffic: four small Fargate tasks, the load balancer, `db.t4g.micro`,
public IPv4 addresses and the secrets. Check current AWS prices for your
region.

**Network.** The database is in private subnets and admits only the tasks'
security group. By default the tasks run in public subnets with public IPs,
so they reach the model, AWS APIs and webhook receivers without a NAT
gateway; their security group admits only the load balancer. Set
`nat_gateway = true` to run them in private subnets behind one NAT gateway
instead (about $35 a month more, plus data). S3 traffic goes through a free
gateway endpoint either way.

**The database.** The services sign in as `noemr_service` with
`DB_AUTH=aws-iam`: a 15-minute token signed with the task role for each
connection, so no database password is stored for them. The task role may
connect as that user only (`rds-db:connect`), and may read and write the
bucket and use the key. The `db-setup` task signs in as the admin user with
the password RDS keeps in Secrets Manager (only its execution role may read
it) and runs [`sql/service-role.sql`](sql/service-role.sql) with `rds=1`,
which creates `noemr_service` with `rds_iam`.

Every task opens up to three connection pools of `db_pool_size` (3)
connections each. Keep the sum over the services of `max × 3 ×
db_pool_size`, plus a few for the migration, below the instance's
`max_connections` (about 80 on `db.t4g.micro`). The defaults come to about
65.

### Checking a deploy

```sh
curl https://<api_host>/health
aws logs tail /ecs/noemr/processor --since 15m
aws ecs describe-services --cluster noemr --services api mcp processor dispatcher \
  --query 'services[].[serviceName,runningCount,desiredCount]' --output table
```

## One host: Docker Compose

```sh
cd deploy/compose
cp env.example .env       # API_HOST, MCP_HOST, NOEMR_VERSION, sign-in issuer
./init-secrets.sh         # database URL, vault key, operator token, model key
docker compose up -d
```

To run PostgreSQL on the same host, set `COMPOSE_PROFILES=db` in `.env` and
run `./init-secrets.sh --with-db`, which writes the database password and URL.
The database is reachable only on the Compose network. `backup` writes a
compressed dump to `./backups` every `BACKUP_INTERVAL_HOURS` and keeps
`BACKUP_KEEP_DAYS`. [`backup.sh`](compose/backup.sh) shows how to restore one.
The dumps stay on the host until you copy them off.

`migrate` runs first and exits. Then `api`, `mcp-server`, `processor` and
`dispatcher` start, and Caddy gets certificates for `API_HOST` and `MCP_HOST`.
Only Caddy publishes ports. Containers run read-only, as uid 1000, with no
Linux capabilities. The workers run in their usual loop (`poll` mode). To
upgrade, change `NOEMR_VERSION` and run `docker compose up -d` again:
migrations run before the new services start.

### Images

The `images` workflow publishes the five images to
`ghcr.io/no-emr/platform-<service>` for linux/amd64 and arm64 when a `v*`
tag is pushed. Until a release tag has published them, build your own and set
`NOEMR_REGISTRY` and `NOEMR_VERSION`:

```sh
for s in api mcp-server processor dispatcher migrate; do
  docker build -t "$REGISTRY/platform-$s:$TAG" -f "cmd/$s/Dockerfile" . && docker push "$REGISTRY/platform-$s:$TAG"
done
```

## Before you go live

- Back up the vault key if you use a local one, apart from the database.
  Cloud KMS and AWS KMS keys are kept by the cloud; do not remove `prevent_destroy`.
- Check that `ENVIRONMENT=production` and `WEBHOOK_ALLOW_PRIVATE=false`.
- Sign in with your provider and call `GET /v1/me`.
- Create a tenant with the operator token and check that its API key works.
- Upload a document and check that it is processed and its webhook arrives.
- Open a share link from a phone to check HTTPS and the viewer.
- Run a restore drill: a Cloud SQL backup, an RDS snapshot or a Compose dump, into a new database.
