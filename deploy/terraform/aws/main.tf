# AWS resources for the NoEMR platform on EKS: the key that wraps every
# tenant's data keys, a bucket for sealed originals, an IAM role for the
# pods (IRSA), and optionally a PostgreSQL database. The cluster itself, its
# ingress controller and DNS are yours.

provider "aws" {
  region = var.region
  default_tags {
    tags = merge({ "app" = "noemr" }, var.tags)
  }
}

data "aws_caller_identity" "current" {}

# ---------------------------------------------------------------- key

resource "aws_kms_key" "platform" {
  description             = "${var.name}: wraps tenant data keys (VAULT_DEFAULT_KEK)"
  enable_key_rotation     = true
  deletion_window_in_days = 30
  # Destroying this key crypto-shreds every tenant on it
  lifecycle {
    prevent_destroy = true
  }
}

resource "aws_kms_alias" "platform" {
  name          = "alias/${var.name}-platform"
  target_key_id = aws_kms_key.platform.key_id
}

# ---------------------------------------------------------------- bucket

resource "aws_s3_bucket" "sources" {
  bucket_prefix = "${var.name}-sources-"
}

resource "aws_s3_bucket_ownership_controls" "sources" {
  bucket = aws_s3_bucket.sources.id
  rule {
    object_ownership = "BucketOwnerEnforced"
  }
}

resource "aws_s3_bucket_public_access_block" "sources" {
  bucket                  = aws_s3_bucket.sources.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

# Objects are sealed by the vault already; SSE-KMS adds encryption at rest
resource "aws_s3_bucket_server_side_encryption_configuration" "sources" {
  bucket = aws_s3_bucket.sources.id
  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm     = "aws:kms"
      kms_master_key_id = aws_kms_key.platform.arn
    }
    bucket_key_enabled = true
  }
}

# No versioning: removing a document or erasing a record must not leave
# old versions behind
resource "aws_s3_bucket_versioning" "sources" {
  bucket = aws_s3_bucket.sources.id
  versioning_configuration {
    status = "Disabled"
  }
}

resource "aws_s3_bucket_lifecycle_configuration" "sources" {
  bucket = aws_s3_bucket.sources.id
  rule {
    id     = "abort-incomplete-uploads"
    status = "Enabled"
    filter {}
    abort_incomplete_multipart_upload {
      days_after_initiation = 1
    }
  }
}

data "aws_iam_policy_document" "tls_only" {
  statement {
    sid       = "TLSOnly"
    effect    = "Deny"
    actions   = ["s3:*"]
    resources = [aws_s3_bucket.sources.arn, "${aws_s3_bucket.sources.arn}/*"]
    principals {
      type        = "*"
      identifiers = ["*"]
    }
    condition {
      test     = "Bool"
      variable = "aws:SecureTransport"
      values   = ["false"]
    }
  }
}

resource "aws_s3_bucket_policy" "sources" {
  bucket     = aws_s3_bucket.sources.id
  policy     = data.aws_iam_policy_document.tls_only.json
  depends_on = [aws_s3_bucket_public_access_block.sources]
}

# ---------------------------------------------------------------- pod role (IRSA)

data "aws_iam_policy_document" "assume" {
  statement {
    actions = ["sts:AssumeRoleWithWebIdentity"]
    principals {
      type        = "Federated"
      identifiers = [var.eks_oidc_provider_arn]
    }
    condition {
      test     = "StringEquals"
      variable = "${var.eks_oidc_issuer}:sub"
      values   = ["system:serviceaccount:${var.namespace}:${var.service_account}"]
    }
    condition {
      test     = "StringEquals"
      variable = "${var.eks_oidc_issuer}:aud"
      values   = ["sts.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "platform" {
  name_prefix        = "${var.name}-platform-"
  assume_role_policy = data.aws_iam_policy_document.assume.json
}

data "aws_iam_policy_document" "platform" {
  statement {
    sid       = "Sources"
    actions   = ["s3:GetObject", "s3:PutObject", "s3:DeleteObject"]
    resources = ["${aws_s3_bucket.sources.arn}/*"]
  }
  statement {
    sid       = "ListSources"
    actions   = ["s3:ListBucket"]
    resources = [aws_s3_bucket.sources.arn]
  }
  statement {
    sid       = "WrapTenantKeys"
    actions   = ["kms:Encrypt", "kms:Decrypt", "kms:GenerateDataKey", "kms:DescribeKey"]
    resources = [aws_kms_key.platform.arn]
  }
}

# rds-db:connect lets the pods sign in as the service role with IAM tokens
data "aws_iam_policy_document" "db_connect" {
  count = var.create_database && var.db_iam_auth ? 1 : 0
  statement {
    sid       = "DatabaseSignIn"
    actions   = ["rds-db:connect"]
    resources = ["arn:aws:rds-db:${var.region}:${data.aws_caller_identity.current.account_id}:dbuser:${aws_db_instance.db[0].resource_id}/${var.db_service_role}"]
  }
}

resource "aws_iam_role_policy" "db_connect" {
  count  = var.create_database && var.db_iam_auth ? 1 : 0
  name   = "database-sign-in"
  role   = aws_iam_role.platform.id
  policy = data.aws_iam_policy_document.db_connect[0].json
}

resource "aws_iam_role_policy" "platform" {
  role   = aws_iam_role.platform.id
  policy = data.aws_iam_policy_document.platform.json
}

# ---------------------------------------------------------------- database

resource "aws_db_subnet_group" "db" {
  count       = var.create_database ? 1 : 0
  name_prefix = "${var.name}-"
  subnet_ids  = var.db_subnet_ids
}

resource "aws_security_group" "db" {
  count       = var.create_database ? 1 : 0
  name_prefix = "${var.name}-db-"
  vpc_id      = var.vpc_id
  ingress {
    from_port       = 5432
    to_port         = 5432
    protocol        = "tcp"
    security_groups = var.db_client_security_group_ids
  }
}

resource "aws_db_parameter_group" "db" {
  count       = var.create_database ? 1 : 0
  name_prefix = "${var.name}-pg16-"
  family      = "postgres16"
  parameter {
    name  = "rds.force_ssl"
    value = "1"
  }
}

resource "aws_db_instance" "db" {
  count                       = var.create_database ? 1 : 0
  identifier_prefix           = "${var.name}-"
  engine                      = "postgres"
  engine_version              = "16"
  instance_class              = var.db_instance_class
  allocated_storage           = var.db_allocated_storage
  storage_encrypted           = true
  db_name                     = "noemr"
  username                    = "noemr_owner"
  manage_master_user_password = true
  # The master user is for setup only (deploy/sql/service-role.sql); the
  # services sign in with IAM tokens when db_iam_auth is on
  iam_database_authentication_enabled = var.db_iam_auth
  db_subnet_group_name                = aws_db_subnet_group.db[0].name
  vpc_security_group_ids              = [aws_security_group.db[0].id]
  parameter_group_name                = aws_db_parameter_group.db[0].name
  backup_retention_period             = 7
  deletion_protection                 = var.deletion_protection
  skip_final_snapshot                 = !var.deletion_protection
  final_snapshot_identifier           = var.deletion_protection ? "${var.name}-final" : null
  auto_minor_version_upgrade          = true
  copy_tags_to_snapshot               = true
}
