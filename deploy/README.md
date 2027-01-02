# Deploying NoEMR

Three ways to run the platform outside a laptop. All of them use the images
published for each release (`ghcr.io/no-emr/platform-<service>:<version>`,
linux/amd64 and arm64) and PostgreSQL 16: a managed database (RDS, Cloud
SQL) or your own, or one that Compose or the chart runs for you.

| | What it is | Use it for |
|---|---|---|
| [`compose/`](compose/) | Docker Compose on one host, Caddy for TLS | A small clinic or a pilot on one VM |
| [`helm/noemr/`](helm/noemr/) | A Helm chart for any Kubernetes | EKS, GKE, AKS or your own cluster |
| [`terraform/aws/`](terraform/aws/), [`terraform/gcp/`](terraform/gcp/) | The cloud resources the chart needs | A KMS key, a bucket, a pod identity and a database on AWS or Google Cloud |

The development stack at the repository root (`docker-compose.yml`) is not
for production: it has fixed passwords, pgAdmin, a local sign-in issuer and
open webhooks.

## What every deployment needs

| | Setting | Notes |
|---|---|---|
| Database | `DATABASE_URL`, `DB_AUTH` | PostgreSQL 16. Services and migrations connect as one role that owns the tables; each tenant transaction runs as `noemr_app`, so row-level security applies. Use TLS (`sslmode=verify-full` or `require`). Sign in with a password in the URL, or with the pod's cloud identity ([below](#database-sign-in-without-a-password)). |
| Vault key | `VAULT_PROVIDER`, `VAULT_DEFAULT_KEK` | `local` with `VAULT_LOCAL_KEK`, or a key service: `awskms` or `gcpkms` ([ENCRYPTION.md §5](../docs/security/ENCRYPTION.md)). Back up a local key apart from the database: without it nothing encrypted can be read. |
| Originals | `STORAGE_BACKEND` | `file` (a volume), `s3` (AWS or S3-compatible) or `gcs`, with `STORAGE_BUCKET`. Objects are sealed by the vault before they are written. |
| Sign-in | `NOEMR_OIDC_ISSUERS` | Your OpenID Connect provider ([SIGN_IN.md](../docs/deploy/SIGN_IN.md)). |
| Operator token | `ADMIN_TOKENS` | SHA-256 hex of each token (`api hash-token <token>`), for `/v1/admin`. |
| Model | `AI_PRIMARY_PROVIDER` and its key | Claude, or any OpenAI-compatible server (`OPENAI_BASE_URL`). |
| HTTPS | | Share links open in a browser at `<API>/s/<id>#<key>`; the viewer decrypts with WebCrypto, which needs HTTPS. |

Any setting can be read from a file instead: set `<SETTING>_FILE` to its path.
A missing file leaves the setting unset. A file that exists but cannot be read
stops the service at start. Compose and the chart mount every secret this
way, so no secret is in the environment.

## The database

| | Runs where | Backups | Use it for |
|---|---|---|---|
| RDS or Cloud SQL | The cloud provider, made by `terraform/aws` or `terraform/gcp` | Automated, point-in-time | Production on AWS or Google Cloud |
| Your own PostgreSQL 16 | Anywhere `DATABASE_URL` reaches | Yours | An existing database server |
| Bundled, Compose | A `db` container on the host (`COMPOSE_PROFILES=db`) | `pg_dump` to `./backups` every 24 hours | One clinic server |
| Bundled, Helm | A one-pod StatefulSet (`postgresql.enabled=true`) | `pg_dump` CronJob to a kept volume | A trial or a single-node cluster |

The bundled databases are one instance each, with no replica or
point-in-time recovery. For those, use a managed database or an operator such
as CloudNativePG, and point `DATABASE_URL` at it. The migrations need no
superuser and no extensions.

A dump holds the database, not the vault key. Copy both off the host, to
different places, and run a restore drill.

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

`migrate` runs first and exits. Then `api`, `mcp-server`, `processor` and
`dispatcher` start, and Caddy gets certificates for `API_HOST` and `MCP_HOST`.
Only Caddy publishes ports. Containers run read-only, as uid 1000, with no
Linux capabilities. To upgrade, change `NOEMR_VERSION` and run
`docker compose up -d` again: migrations run before the new services start.

## Kubernetes: the Helm chart

```sh
kubectl create namespace noemr
kubectl -n noemr create secret generic noemr-secrets \
  --from-file=database_url=./database_url \
  --from-file=vault_local_kek=./vault_local_kek \
  --from-file=admin_tokens=./admin_tokens \
  --from-file=claude_api_key=./claude_api_key
helm install noemr deploy/helm/noemr -n noemr \
  --set secrets.existingSecret=noemr-secrets \
  -f my-values.yaml
```

- A pre-install and pre-upgrade Job runs migrations. A failed migration
  stops the upgrade before any service changes.
- With `postgresql.enabled=true`, the chart runs PostgreSQL 16 as a StatefulSet
  and makes its password and `database_url`, so leave that key out of your
  Secret. The password Secret and the volumes are kept on uninstall. The
  migration then runs as a Job of the release, and the services wait for it.
  A CronJob dumps the database nightly to a kept volume
  (`postgresql.backup`). Only the release's pods can reach the database.
- Secrets come from a Secret you manage: External Secrets, Sealed Secrets or
  the cloud secret store CSI driver. Each key is mounted as a file.
- With `STORAGE_BACKEND=file`, the chart makes a volume (`ReadWriteMany` by
  default). Use `s3` or `gcs` to run more than one replica on any storage class.
- NetworkPolicies let nothing reach the processor or dispatcher. The api and
  mcp-server accept traffic only from `networkPolicy.ingressFrom`.
- Pods run as non-root with a read-only root filesystem, and service
  account tokens are not mounted.
- For a key service or a bucket, annotate the service account:
  `eks.amazonaws.com/role-arn` (IRSA) or `iam.gke.io/gcp-service-account`
  (Workload Identity).

`ci/*-values.yaml` in the chart are example values for EKS, GKE, a trial
install and the bundled database. CI renders the chart with each of them.

## Database sign-in without a password

With `DB_AUTH=aws-iam` or `DB_AUTH=gcp-iam`, each new connection signs in
with a short-lived token from the pod's cloud identity (IRSA or Workload
Identity). No database password is stored anywhere. `DATABASE_URL` names the
user and host, carries no password, and must use TLS (`sslmode=require` or
`verify-full`). The services refuse anything else.

Both Terraform modules turn this on by default (`db_iam_auth`). They set up
the database side and put `DB_AUTH` in `helm_values`. Then, once, before the
first install, connect as the admin user and run
[`sql/service-role.sql`](sql/service-role.sql). It creates the roles the
platform switches to and grants them to the service role. The service role
then needs no superuser or `CREATEROLE`.

**AWS (RDS IAM authentication).** The instance has IAM authentication on, and
the pod role may `rds-db:connect` as `db_service_role` (`noemr_service`).
The admin is `noemr_owner`, whose password is in Secrets Manager:

```sh
psql "postgres://noemr_owner@<endpoint>/noemr?sslmode=require" \
  -v service_role=noemr_service -v rds=1 -f deploy/sql/service-role.sql
terraform output -raw database_url   # the services' database_url
```

Set `DB_AWS_REGION` when the pod's region is not the database's. To verify
the server certificate, mount the RDS CA bundle and add
`sslmode=verify-full&sslrootcert=<path>`.

**Google Cloud (Cloud SQL IAM database authentication).** The instance has
`cloudsql.iam_authentication` on. The service account is a database user
(its email without `.gserviceaccount.com`) with `cloudsql.client` and
`cloudsql.instanceUser`. The admin is `noemr_owner`:

```sh
psql "$(terraform output -raw database_url)" \
  -v service_role="$(terraform output -raw database_service_role)" -f deploy/sql/service-role.sql
terraform output -raw database_url_iam   # the services' database_url
```

Tokens are checked only when a connection opens, so open connections
outlive them; `DB_CONN_MAX_LIFETIME` (default 1h) recycles connections.
[`scripts/test-db-roles.sh`](../scripts/test-db-roles.sh) runs the
integration tests as such a limited role over TLS, and CI runs it too.

## AWS

`terraform/aws` creates:

- a KMS key with rotation, and `prevent_destroy`, because destroying it
  shreds every tenant;
- an S3 bucket: private, TLS only, SSE-KMS, no versioning, so removed
  documents leave no copies;
- an IAM role for the chart's service account through IRSA, allowed only
  that bucket and that key;
- optionally, RDS PostgreSQL 16 with forced TLS, encrypted storage, backups,
  and the master password in Secrets Manager.

The EKS cluster, its ingress controller (for example the AWS Load Balancer
Controller) and DNS are yours.

```sh
cd deploy/terraform/aws
cp terraform.tfvars.example terraform.tfvars   # region, cluster OIDC provider, VPC
terraform init && terraform apply
terraform output -raw helm_values > ../../helm/aws-values.yaml
```

Run the one-time database setup ([below](#database-sign-in-without-a-password)).
Put `terraform output -raw database_url` in the Kubernetes Secret as
`database_url`, with the other secrets, and install the chart with
`-f aws-values.yaml`. With `db_iam_auth = false`, build `database_url` from
the endpoint and the Secrets Manager password instead.

## Google Cloud

`terraform/gcp` creates:

- a Cloud KMS key ring and key with 90-day rotation and `prevent_destroy`;
- a Cloud Storage bucket: uniform access, public access prevention, no
  versioning, no soft delete;
- a service account allowed only that bucket and that key, bound to the
  chart's Kubernetes service account through Workload Identity;
- optionally, Cloud SQL PostgreSQL 16 on a private IP, encrypted connections
  only, with point-in-time recovery.

```sh
cd deploy/terraform/gcp
cp terraform.tfvars.example terraform.tfvars   # project, region, VPC
terraform init && terraform apply
terraform output -raw helm_values > ../../helm/gcp-values.yaml
terraform output -raw database_url_iam          # for the Secret, with IAM sign-in (the default)
```

Run the one-time database setup ([below](#database-sign-in-without-a-password)).
`database_url` is the admin's URL for that setup, or for the services when
`db_iam_auth = false`. It carries a password: keep it out of files in the repo.

The GKE cluster needs Workload Identity enabled. The VPC needs private
services access for Cloud SQL.

## Before you go live

- Back up the database, and the local vault key if you use one, to different places.
  The bundled databases' dumps stay on the host or in the cluster until you copy them off.
- Check that `ENVIRONMENT=production` and `WEBHOOK_ALLOW_PRIVATE=false`.
- Sign in with your provider and call `GET /v1/me`.
- Create a tenant with the operator token and check that its API key works.
- Open a share link from a phone to check HTTPS and the viewer.
- Run a restore drill.
