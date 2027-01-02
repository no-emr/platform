output "kms_key" {
  description = "VAULT_DEFAULT_KEK is gcpkms://<this>"
  value       = google_kms_crypto_key.platform.id
}

output "bucket" {
  value = google_storage_bucket.sources.name
}

output "service_account_email" {
  description = "Annotate the chart's service account with iam.gke.io/gcp-service-account"
  value       = google_service_account.platform.email
}

output "database_url_iam" {
  description = "DATABASE_URL for the services with IAM sign-in (no password)"
  value = var.create_database && var.db_iam_auth ? format("postgres://%s@%s:5432/noemr?sslmode=require",
  urlencode(local.db_iam_user), google_sql_database_instance.db[0].private_ip_address) : null
}

output "database_service_role" {
  description = "service_role for deploy/sql/service-role.sql"
  value       = var.create_database && var.db_iam_auth ? local.db_iam_user : null
}

output "database_url" {
  description = "DATABASE_URL of noemr_owner, for setup (sensitive: it carries the password)"
  sensitive   = true
  value = var.create_database ? format("postgres://noemr_owner:%s@%s:5432/noemr?sslmode=require",
  random_password.db[0].result, google_sql_database_instance.db[0].private_ip_address) : null
}

output "helm_values" {
  description = "Values for deploy/helm/noemr; add the Secret (DATABASE_URL, model key, operator token)"
  value = yamlencode({
    serviceAccount = {
      name        = var.service_account
      annotations = { "iam.gke.io/gcp-service-account" = google_service_account.platform.email }
    }
    config = {
      VAULT_PROVIDER    = "gcpkms"
      VAULT_DEFAULT_KEK = "gcpkms://${google_kms_crypto_key.platform.id}"
      STORAGE_BACKEND   = "gcs"
      STORAGE_BUCKET    = google_storage_bucket.sources.name
      DB_AUTH           = var.create_database && var.db_iam_auth ? "gcp-iam" : "password"
    }
  })
}
