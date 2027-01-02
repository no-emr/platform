# Deploying NoEMR

Three ways to run the platform outside a laptop. All of them use the images
published for each release (`ghcr.io/no-emr/platform-<service>:<version>`,
linux/amd64 and arm64) and a PostgreSQL 16 database that you provide.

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
| Database | `DATABASE_URL` | PostgreSQL 16. Services and migrations connect as the database owner; each tenant transaction runs as `noemr_app`, which the first migration creates, so row-level security applies. Use TLS (`sslmode=verify-full` or `require`). |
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

## One host: Docker Compose

```sh
cd deploy/compose
cp env.example .env       # API_HOST, MCP_HOST, NOEMR_VERSION, sign-in issuer
./init-secrets.sh         # database URL, vault key, operator token, model key
docker compose up -d
```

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

`ci/*-values.yaml` in the chart are example values for EKS, GKE and a trial
install. CI renders the chart with each of them.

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

Build `database_url` from the RDS endpoint and the Secrets Manager secret. Put
it with the other secrets in the Kubernetes Secret, then install the chart
with `-f aws-values.yaml`.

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
terraform output -raw database_url              # for the Secret; keep it out of files in the repo
```

The GKE cluster needs Workload Identity enabled. The VPC needs private
services access for Cloud SQL.

## Before you go live

- Back up the database, and the local vault key if you use one, to different places.
- Check that `ENVIRONMENT=production` and `WEBHOOK_ALLOW_PRIVATE=false`.
- Sign in with your provider and call `GET /v1/me`.
- Create a tenant with the operator token and check that its API key works.
- Open a share link from a phone to check HTTPS and the viewer.
- Run a restore drill.
