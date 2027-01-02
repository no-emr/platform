# NoEMR platform on Google Cloud, managed services only, billed by use:
#
#   api, mcp       Cloud Run services, public, scale to zero
#   processor      Cloud Run service, private, drain mode: works only while a
#   dispatcher     request to /drain runs, then scales to zero
#   wake           Cloud Tasks: the api wakes the processor after an upload,
#                  the processor and writes wake the dispatcher
#   schedule       Cloud Scheduler: a drain of each worker every minute
#                  (retries, webhook backoff, deletion windows, lost wakes)
#   migrate        Cloud Run jobs run by each deploy: database setup, then
#   db-setup       migrations, before the services change
#   database       Cloud SQL PostgreSQL 16 on a private IP, IAM sign-in
#   key            Cloud KMS key wrapping every tenant's data keys
#   originals      Cloud Storage bucket, no versioning, no soft delete
#   secrets        Secret Manager: operator token hash, model API key
#   images         Artifact Registry
#
# Cloud SQL is the one part billed while idle. deploy.sh builds the images
# and applies this; deploy/README.md explains it.

provider "google" {
  project = var.project_id
  region  = var.region
}

data "google_project" "this" {}

locals {
  labels = merge({ app = "noemr" }, var.labels)
  apis = [
    "artifactregistry.googleapis.com", "cloudkms.googleapis.com", "cloudscheduler.googleapis.com",
    "cloudtasks.googleapis.com", "compute.googleapis.com", "iam.googleapis.com", "run.googleapis.com",
    "secretmanager.googleapis.com", "servicenetworking.googleapis.com", "sqladmin.googleapis.com",
  ]
  sa = google_service_account.platform.email
  # Cloud SQL names an IAM database user after its service account
  db_user = trimsuffix(local.sa, ".gserviceaccount.com")

  # Cloud Run's deterministic URLs, known before the services exist
  url = { for s in ["api", "mcp", "processor", "dispatcher"] :
  s => "https://${var.name}-${s}-${data.google_project.this.number}.${var.region}.run.app" }

  registry = "${var.region}-docker.pkg.dev/${var.project_id}/${google_artifact_registry_repository.images.repository_id}"
  image    = { for s in ["api", "mcp-server", "processor", "dispatcher", "migrate"] : s => "${local.registry}/platform-${s}:${var.image_tag}" }
  postgres = "${var.region}-docker.pkg.dev/${var.project_id}/${google_artifact_registry_repository.dockerhub.repository_id}/library/postgres:16"

  database_url = format("postgres://%s@%s:5432/noemr?sslmode=require",
  urlencode(local.db_user), google_sql_database_instance.db.private_ip_address)

  # Settings every service and the migration get
  env = merge({
    ENVIRONMENT                = "production"
    BUS_PROVIDER               = "postgres"
    DATABASE_URL               = local.database_url
    DB_AUTH                    = "gcp-iam"
    DB_MAX_OPEN_CONNS          = tostring(var.db_pool_size)
    DB_MAX_IDLE_CONNS          = "1"
    VAULT_PROVIDER             = "gcpkms"
    VAULT_DEFAULT_KEK          = "gcpkms://${google_kms_crypto_key.platform.id}"
    STORAGE_BACKEND            = "gcs"
    STORAGE_BUCKET             = google_storage_bucket.sources.name
    NOEMR_OIDC_ISSUERS         = var.oidc_issuers
    WEBHOOK_ALLOW_PRIVATE      = "false"
    AI_PRIMARY_PROVIDER        = var.ai_provider
    NOEMR_WAKE_QUEUE           = google_cloud_tasks_queue.wake.id
    NOEMR_WAKE_SERVICE_ACCOUNT = local.sa
    NOEMR_WAKE_PROCESSOR_URL   = local.url.processor
    NOEMR_WAKE_DISPATCHER_URL  = local.url.dispatcher
    },
    var.ai_model == "" ? {} : { (var.ai_provider == "claude" ? "CLAUDE_MODEL" : "OPENAI_MODEL") = var.ai_model },
    var.openai_base_url == "" ? {} : { OPENAI_BASE_URL = var.openai_base_url },
  )
  model_key_setting = var.ai_provider == "claude" ? "CLAUDE_API_KEY" : "OPENAI_API_KEY"

  # Secret Manager secrets are mounted as files and read through *_FILE
  secret_path = { for k in ["admin_tokens", "model_api_key"] : k => "/secrets/${k}/value" }

  services = {
    api = {
      image   = local.image["api"], public = true, max = var.max_instances.api, concurrency = 40, timeout = "300s"
      cpu     = "1", memory = "512Mi"
      env     = { SERVICE_NAME = "api", API_PORT = "8080", ADMIN_TOKENS_FILE = local.secret_path.admin_tokens }
      secrets = { admin_tokens = google_secret_manager_secret.admin_tokens.secret_id }
    }
    mcp = {
      image   = local.image["mcp-server"], public = true, max = var.max_instances.mcp, concurrency = 40, timeout = "300s"
      cpu     = "1", memory = "512Mi"
      env     = { SERVICE_NAME = "mcp-server", MCP_PORT = "8080", NOEMR_MCP_PUBLIC_URL = "${local.url.mcp}/mcp" }
      secrets = {}
    }
    processor = {
      image = local.image["processor"], public = false, max = var.max_instances.processor, concurrency = 2, timeout = "900s"
      cpu   = "1", memory = "1Gi"
      env = { SERVICE_NAME = "processor", NOEMR_WORKER_MODE = "drain", NOEMR_DRAIN_BUDGET = "10m",
      "${local.model_key_setting}_FILE" = local.secret_path.model_api_key }
      secrets = { model_api_key = google_secret_manager_secret.model_api_key.secret_id }
    }
    dispatcher = {
      image   = local.image["dispatcher"], public = false, max = var.max_instances.dispatcher, concurrency = 4, timeout = "900s"
      cpu     = "1", memory = "512Mi"
      env     = { SERVICE_NAME = "dispatcher", NOEMR_WORKER_MODE = "drain", NOEMR_DRAIN_BUDGET = "10m" }
      secrets = {}
    }
  }
}

resource "google_project_service" "apis" {
  for_each           = toset(local.apis)
  service            = each.value
  disable_on_destroy = false
}

# ---------------------------------------------------------------- network

# The services reach Cloud SQL's private IP through this subnet (Direct VPC
# egress); everything else (the model, webhooks, Google APIs) goes out directly
resource "google_compute_network" "vpc" {
  name                    = var.name
  auto_create_subnetworks = false
  depends_on              = [google_project_service.apis]
}

resource "google_compute_subnetwork" "run" {
  name                     = "${var.name}-run"
  region                   = var.region
  network                  = google_compute_network.vpc.id
  ip_cidr_range            = var.subnet_cidr
  private_ip_google_access = true
}

resource "google_compute_global_address" "sql" {
  name          = "${var.name}-sql"
  purpose       = "VPC_PEERING"
  address_type  = "INTERNAL"
  prefix_length = 20
  network       = google_compute_network.vpc.id
}

resource "google_service_networking_connection" "sql" {
  network                 = google_compute_network.vpc.id
  service                 = "servicenetworking.googleapis.com"
  reserved_peering_ranges = [google_compute_global_address.sql.name]
  # Removing the peering while Cloud SQL still uses it fails; destroy leaves it
  deletion_policy = "ABANDON"
}

# ---------------------------------------------------------------- key

resource "google_kms_key_ring" "noemr" {
  name       = var.name
  location   = var.region
  depends_on = [google_project_service.apis]
}

resource "google_kms_crypto_key" "platform" {
  name            = "platform"
  key_ring        = google_kms_key_ring.noemr.id
  purpose         = "ENCRYPT_DECRYPT"
  rotation_period = "7776000s" # 90 days; old versions still decrypt
  labels          = local.labels
  # Destroying this key crypto-shreds every tenant on it
  lifecycle {
    prevent_destroy = true
  }
}

# ---------------------------------------------------------------- originals

resource "random_id" "suffix" {
  byte_length = 4
}

resource "google_storage_bucket" "sources" {
  name                        = "${var.name}-sources-${random_id.suffix.hex}"
  location                    = var.region
  uniform_bucket_level_access = true
  public_access_prevention    = "enforced"
  labels                      = local.labels
  # No versioning and no soft delete: removing a document or erasing a
  # record must not leave copies behind
  versioning {
    enabled = false
  }
  soft_delete_policy {
    retention_duration_seconds = 0
  }
  lifecycle_rule {
    condition {
      age = 1
    }
    action {
      type = "AbortIncompleteMultipartUpload"
    }
  }
}

# ---------------------------------------------------------------- identity

# Every service and the migration run as this account: they share one
# database role, which owns the tables
resource "google_service_account" "platform" {
  account_id   = "${var.name}-platform"
  display_name = "NoEMR platform services"
  depends_on   = [google_project_service.apis]
}

resource "google_storage_bucket_iam_member" "sources" {
  bucket = google_storage_bucket.sources.name
  role   = "roles/storage.objectUser"
  member = "serviceAccount:${local.sa}"
}

resource "google_kms_crypto_key_iam_member" "platform" {
  crypto_key_id = google_kms_crypto_key.platform.id
  role          = "roles/cloudkms.cryptoKeyEncrypterDecrypter"
  member        = "serviceAccount:${local.sa}"
}

resource "google_project_iam_member" "sql" {
  for_each = toset(["roles/cloudsql.client", "roles/cloudsql.instanceUser"])
  project  = var.project_id
  role     = each.value
  member   = "serviceAccount:${local.sa}"
}

# Wake tasks carry an OIDC token of this account: creating them needs actAs
resource "google_service_account_iam_member" "wake_act_as" {
  service_account_id = google_service_account.platform.name
  role               = "roles/iam.serviceAccountUser"
  member             = "serviceAccount:${local.sa}"
}

# The database setup job alone reads the admin password
resource "google_service_account" "setup" {
  account_id   = "${var.name}-db-setup"
  display_name = "NoEMR database setup"
  depends_on   = [google_project_service.apis]
}

# ---------------------------------------------------------------- database

resource "google_sql_database_instance" "db" {
  name                = "${var.name}-${random_id.suffix.hex}"
  database_version    = "POSTGRES_16"
  region              = var.region
  deletion_protection = var.deletion_protection
  settings {
    edition           = "ENTERPRISE"
    tier              = var.db_tier
    availability_type = var.db_high_availability ? "REGIONAL" : "ZONAL"
    disk_type         = "PD_SSD"
    disk_size         = 10
    disk_autoresize   = true
    user_labels       = local.labels
    ip_configuration {
      ipv4_enabled    = false
      private_network = google_compute_network.vpc.id
      ssl_mode        = "ENCRYPTED_ONLY"
    }
    backup_configuration {
      enabled                        = true
      point_in_time_recovery_enabled = true
      start_time                     = "03:00"
    }
    database_flags {
      name  = "cloudsql.iam_authentication"
      value = "on"
    }
    database_flags {
      name  = "max_connections"
      value = tostring(var.db_max_connections)
    }
  }
  depends_on = [google_service_networking_connection.sql]
}

resource "google_sql_database" "noemr" {
  name     = "noemr"
  instance = google_sql_database_instance.db.name
}

resource "random_password" "owner" {
  length  = 32
  special = false
}

# The admin user: only the setup job signs in as it
resource "google_sql_user" "owner" {
  name     = "noemr_owner"
  instance = google_sql_database_instance.db.name
  password = random_password.owner.result
}

# The services' user: the service account, signing in with its token
resource "google_sql_user" "service" {
  name     = local.db_user
  instance = google_sql_database_instance.db.name
  type     = "CLOUD_IAM_SERVICE_ACCOUNT"
}

# ---------------------------------------------------------------- secrets

resource "google_secret_manager_secret" "owner_password" {
  secret_id = "${var.name}-db-owner-password"
  labels    = local.labels
  replication {
    auto {}
  }
  depends_on = [google_project_service.apis]
}

resource "google_secret_manager_secret_version" "owner_password" {
  secret      = google_secret_manager_secret.owner_password.id
  secret_data = random_password.owner.result
}

resource "google_secret_manager_secret_iam_member" "owner_password" {
  secret_id = google_secret_manager_secret.owner_password.id
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${google_service_account.setup.email}"
}

# Values are added by deploy.sh, not Terraform, so they stay out of its state
resource "google_secret_manager_secret" "admin_tokens" {
  secret_id = "${var.name}-admin-tokens"
  labels    = local.labels
  replication {
    auto {}
  }
  depends_on = [google_project_service.apis]
}

resource "google_secret_manager_secret" "model_api_key" {
  secret_id = "${var.name}-model-api-key"
  labels    = local.labels
  replication {
    auto {}
  }
  depends_on = [google_project_service.apis]
}

resource "google_secret_manager_secret_iam_member" "platform" {
  for_each = {
    admin_tokens  = google_secret_manager_secret.admin_tokens.id
    model_api_key = google_secret_manager_secret.model_api_key.id
  }
  secret_id = each.value
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${local.sa}"
}

# ---------------------------------------------------------------- images

resource "google_artifact_registry_repository" "images" {
  repository_id = var.name
  location      = var.region
  format        = "DOCKER"
  labels        = local.labels
  depends_on    = [google_project_service.apis]
}

# Docker Hub through Artifact Registry, for postgres:16 (the setup job)
resource "google_artifact_registry_repository" "dockerhub" {
  repository_id = "${var.name}-dockerhub"
  location      = var.region
  format        = "DOCKER"
  mode          = "REMOTE_REPOSITORY"
  labels        = local.labels
  remote_repository_config {
    docker_repository {
      public_repository = "DOCKER_HUB"
    }
  }
  depends_on = [google_project_service.apis]
}

# ---------------------------------------------------------------- jobs

# One-time role setup (deploy/sql/service-role.sql) as the admin user; it
# changes nothing when run again
resource "google_cloud_run_v2_job" "db_setup" {
  name                = "${var.name}-db-setup"
  location            = var.region
  deletion_protection = false
  labels              = local.labels
  template {
    template {
      service_account = google_service_account.setup.email
      max_retries     = 1
      timeout         = "300s"
      vpc_access {
        egress = "PRIVATE_RANGES_ONLY"
        network_interfaces {
          network    = google_compute_network.vpc.id
          subnetwork = google_compute_subnetwork.run.id
        }
      }
      containers {
        image   = local.postgres
        command = ["/bin/sh", "-c"]
        args    = ["printf '%s' \"$SETUP_SQL\" | psql -v service_role=\"$SERVICE_ROLE\" -f -"]
        env {
          name  = "SETUP_SQL"
          value = file("${path.module}/../sql/service-role.sql")
        }
        env {
          name  = "SERVICE_ROLE"
          value = local.db_user
        }
        env {
          name  = "PGHOST"
          value = google_sql_database_instance.db.private_ip_address
        }
        env {
          name  = "PGUSER"
          value = google_sql_user.owner.name
        }
        env {
          name  = "PGDATABASE"
          value = google_sql_database.noemr.name
        }
        env {
          name  = "PGSSLMODE"
          value = "require"
        }
        env {
          name = "PGPASSWORD"
          value_source {
            secret_key_ref {
              secret  = google_secret_manager_secret.owner_password.secret_id
              version = "latest"
            }
          }
        }
      }
    }
  }
  depends_on = [google_secret_manager_secret_iam_member.owner_password, google_secret_manager_secret_version.owner_password]
}

resource "google_cloud_run_v2_job" "migrate" {
  name                = "${var.name}-migrate"
  location            = var.region
  deletion_protection = false
  labels              = local.labels
  template {
    template {
      service_account = local.sa
      max_retries     = 1
      timeout         = "900s"
      vpc_access {
        egress = "PRIVATE_RANGES_ONLY"
        network_interfaces {
          network    = google_compute_network.vpc.id
          subnetwork = google_compute_subnetwork.run.id
        }
      }
      containers {
        image = local.image["migrate"]
        args  = ["up"]
        dynamic "env" {
          for_each = merge(local.env, { SERVICE_NAME = "migrate" })
          content {
            name  = env.key
            value = env.value
          }
        }
      }
    }
  }
  depends_on = [google_sql_user.service, google_project_iam_member.sql]
}

# Each deploy (a new image tag) sets up the roles and migrates before the
# services change. Needs gcloud, signed in, where Terraform runs.
resource "terraform_data" "migrated" {
  triggers_replace = [var.image_tag, google_cloud_run_v2_job.migrate.id, google_cloud_run_v2_job.db_setup.id]
  provisioner "local-exec" {
    command = <<-EOT
      set -e
      gcloud run jobs execute ${google_cloud_run_v2_job.db_setup.name} --project ${var.project_id} --region ${var.region} --wait
      gcloud run jobs execute ${google_cloud_run_v2_job.migrate.name} --project ${var.project_id} --region ${var.region} --wait
    EOT
  }
}

# ---------------------------------------------------------------- services

resource "google_cloud_run_v2_service" "svc" {
  for_each            = local.services
  name                = "${var.name}-${each.key}"
  location            = var.region
  ingress             = "INGRESS_TRAFFIC_ALL"
  deletion_protection = false
  labels              = local.labels
  # Tokens for the workers name their deterministic URL
  custom_audiences = each.value.public ? [] : [local.url[each.key]]
  template {
    service_account                  = local.sa
    timeout                          = each.value.timeout
    max_instance_request_concurrency = each.value.concurrency
    scaling {
      min_instance_count = 0
      max_instance_count = each.value.max
    }
    vpc_access {
      egress = "PRIVATE_RANGES_ONLY"
      network_interfaces {
        network    = google_compute_network.vpc.id
        subnetwork = google_compute_subnetwork.run.id
      }
    }
    containers {
      image = each.value.image
      ports {
        container_port = 8080
      }
      resources {
        limits = {
          cpu    = each.value.cpu
          memory = each.value.memory
        }
        # Billed only while a request runs
        cpu_idle          = true
        startup_cpu_boost = true
      }
      dynamic "env" {
        for_each = merge(local.env, each.value.env)
        content {
          name  = env.key
          value = env.value
        }
      }
      dynamic "volume_mounts" {
        for_each = each.value.secrets
        content {
          name       = volume_mounts.key
          mount_path = "/secrets/${volume_mounts.key}"
        }
      }
    }
    dynamic "volumes" {
      for_each = each.value.secrets
      content {
        name = volumes.key
        secret {
          secret = volumes.value
          items {
            version = "latest"
            path    = "value"
          }
        }
      }
    }
  }
  depends_on = [terraform_data.migrated, google_secret_manager_secret_iam_member.platform]
}

# The api and the MCP server check their own callers (API keys, sign-in)
resource "google_cloud_run_v2_service_iam_member" "public" {
  for_each = { for k, v in local.services : k => v if v.public }
  name     = google_cloud_run_v2_service.svc[each.key].name
  location = var.region
  role     = "roles/run.invoker"
  member   = "allUsers"
}

# Only the platform's account (wake tasks, the schedule) calls the workers
resource "google_cloud_run_v2_service_iam_member" "workers" {
  for_each = { for k, v in local.services : k => v if !v.public }
  name     = google_cloud_run_v2_service.svc[each.key].name
  location = var.region
  role     = "roles/run.invoker"
  member   = "serviceAccount:${local.sa}"
}

# ---------------------------------------------------------------- waking

resource "google_cloud_tasks_queue" "wake" {
  name     = "${var.name}-wake"
  location = var.region
  rate_limits {
    max_dispatches_per_second = 5
    max_concurrent_dispatches = 4
  }
  retry_config {
    max_attempts = 3
    min_backoff  = "10s"
    max_backoff  = "60s"
  }
  depends_on = [google_project_service.apis]
}

resource "google_cloud_tasks_queue_iam_member" "wake" {
  name     = google_cloud_tasks_queue.wake.name
  location = var.region
  role     = "roles/cloudtasks.enqueuer"
  member   = "serviceAccount:${local.sa}"
}

# A drain of each worker every minute: retries that come due, webhook
# backoff, deletion windows that end, and any wake that was lost
resource "google_cloud_scheduler_job" "drain" {
  for_each         = toset(["processor", "dispatcher"])
  name             = "${var.name}-drain-${each.key}"
  region           = var.region
  schedule         = "* * * * *"
  time_zone        = "Etc/UTC"
  attempt_deadline = "900s"
  retry_config {
    retry_count = 0
  }
  http_target {
    http_method = "POST"
    uri         = "${local.url[each.key]}/drain"
    oidc_token {
      service_account_email = local.sa
      audience              = local.url[each.key]
    }
  }
  depends_on = [google_cloud_run_v2_service_iam_member.workers]
}
