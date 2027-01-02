# Google Cloud resources for the NoEMR platform on GKE: the Cloud KMS key
# that wraps every tenant's data keys, a bucket for sealed originals, a
# service account for the pods (Workload Identity), and optionally a Cloud
# SQL PostgreSQL instance. The cluster, its ingress and DNS are yours.

provider "google" {
  project = var.project_id
  region  = var.region
}

locals {
  labels = merge({ app = "noemr" }, var.labels)
}

# ---------------------------------------------------------------- key

resource "google_kms_key_ring" "noemr" {
  name     = var.name
  location = var.region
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

# ---------------------------------------------------------------- bucket

resource "random_id" "bucket" {
  byte_length = 4
}

resource "google_storage_bucket" "sources" {
  name                        = "${var.name}-sources-${random_id.bucket.hex}"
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

# ---------------------------------------------------------------- pod identity

resource "google_service_account" "platform" {
  account_id   = "${var.name}-platform"
  display_name = "NoEMR platform services"
}

resource "google_storage_bucket_iam_member" "sources" {
  bucket = google_storage_bucket.sources.name
  role   = "roles/storage.objectUser"
  member = "serviceAccount:${google_service_account.platform.email}"
}

resource "google_kms_crypto_key_iam_member" "platform" {
  crypto_key_id = google_kms_crypto_key.platform.id
  role          = "roles/cloudkms.cryptoKeyEncrypterDecrypter"
  member        = "serviceAccount:${google_service_account.platform.email}"
}

# The chart's Kubernetes service account acts as the Google one
resource "google_service_account_iam_member" "workload_identity" {
  service_account_id = google_service_account.platform.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "serviceAccount:${var.project_id}.svc.id.goog[${var.namespace}/${var.service_account}]"
}

# ---------------------------------------------------------------- database

resource "google_sql_database_instance" "db" {
  count               = var.create_database ? 1 : 0
  name                = "${var.name}-${random_id.bucket.hex}"
  database_version    = "POSTGRES_16"
  region              = var.region
  deletion_protection = var.deletion_protection
  settings {
    tier              = var.db_tier
    availability_type = "REGIONAL"
    user_labels       = local.labels
    ip_configuration {
      ipv4_enabled    = false
      private_network = var.network
      ssl_mode        = "ENCRYPTED_ONLY"
    }
    backup_configuration {
      enabled                        = true
      point_in_time_recovery_enabled = true
    }
    dynamic "database_flags" {
      for_each = var.db_iam_auth ? [1] : []
      content {
        name  = "cloudsql.iam_authentication"
        value = "on"
      }
    }
  }
}

resource "google_sql_database" "noemr" {
  count    = var.create_database ? 1 : 0
  name     = "noemr"
  instance = google_sql_database_instance.db[0].name
}

resource "random_password" "db" {
  count   = var.create_database ? 1 : 0
  length  = 32
  special = false
}

resource "google_sql_user" "owner" {
  count    = var.create_database ? 1 : 0
  name     = "noemr_owner"
  instance = google_sql_database_instance.db[0].name
  password = random_password.db[0].result
}

# IAM sign-in: the service account is a database user, signing in with its
# OAuth token. Its privileges come from deploy/sql/service-role.sql, run once
# as noemr_owner.
locals {
  db_iam_user = trimsuffix(google_service_account.platform.email, ".gserviceaccount.com")
}

resource "google_sql_user" "service" {
  count    = var.create_database && var.db_iam_auth ? 1 : 0
  name     = local.db_iam_user
  instance = google_sql_database_instance.db[0].name
  type     = "CLOUD_IAM_SERVICE_ACCOUNT"
}

resource "google_project_iam_member" "db_sign_in" {
  for_each = var.create_database && var.db_iam_auth ? toset(["roles/cloudsql.client", "roles/cloudsql.instanceUser"]) : toset([])
  project  = var.project_id
  role     = each.value
  member   = "serviceAccount:${google_service_account.platform.email}"
}
