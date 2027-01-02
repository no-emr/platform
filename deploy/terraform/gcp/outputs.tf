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

output "database_url" {
  description = "DATABASE_URL for the Secret (sensitive: it carries the password)"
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
    }
  })
}
