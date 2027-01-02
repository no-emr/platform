output "kms_key_arn" {
  description = "VAULT_DEFAULT_KEK is awskms://<this>"
  value       = aws_kms_key.platform.arn
}

output "bucket" {
  value = aws_s3_bucket.sources.bucket
}

output "role_arn" {
  description = "Annotate the chart's service account with eks.amazonaws.com/role-arn"
  value       = aws_iam_role.platform.arn
}

output "database_endpoint" {
  value = var.create_database ? aws_db_instance.db[0].endpoint : null
}

output "database_master_secret_arn" {
  description = "Secrets Manager secret with the owner's password; build DATABASE_URL from it"
  value       = var.create_database ? aws_db_instance.db[0].master_user_secret[0].secret_arn : null
}

output "database_url" {
  description = "DATABASE_URL for the services with IAM sign-in (no password); for verify-full, mount the RDS CA bundle and add sslrootcert"
  value = var.create_database && var.db_iam_auth ? format("postgres://%s@%s/noemr?sslmode=require",
  var.db_service_role, aws_db_instance.db[0].endpoint) : null
}

output "helm_values" {
  description = "Values for deploy/helm/noemr; add the Secret (DATABASE_URL, model key, operator token)"
  value = yamlencode({
    serviceAccount = {
      name        = var.service_account
      annotations = { "eks.amazonaws.com/role-arn" = aws_iam_role.platform.arn }
    }
    config = {
      VAULT_PROVIDER    = "awskms"
      VAULT_DEFAULT_KEK = "awskms://${aws_kms_key.platform.arn}"
      STORAGE_BACKEND   = "s3"
      STORAGE_BUCKET    = aws_s3_bucket.sources.bucket
      STORAGE_S3_REGION = var.region
      DB_AUTH           = var.create_database && var.db_iam_auth ? "aws-iam" : "password"
      DB_AWS_REGION     = var.region
    }
  })
}
