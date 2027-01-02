# NoEMR platform on AWS, managed services:
#
#   api, mcp       ECS Fargate services behind an Application Load Balancer
#                  (HTTPS, one host each); they scale on CPU
#   processor      ECS Fargate services in their usual loop (poll mode):
#   dispatcher     Fargate cannot scale a worker to zero, so they always run
#   migrate        one-off Fargate tasks run by each deploy: database setup,
#   db-setup       then migrations, before the services change
#   database       RDS PostgreSQL 16 in private subnets, IAM sign-in
#   key            AWS KMS key wrapping every tenant's data keys
#   originals      S3 bucket, no versioning
#   secrets        Secrets Manager: operator token hash, model API key; RDS
#                  keeps the admin password in its own secret
#   images         ECR, linux/arm64 (Graviton)
#
# deploy.sh builds the images and applies this; deploy/README.md explains it.

provider "aws" {
  region = var.region
  default_tags {
    tags = local.tags
  }
}

data "aws_caller_identity" "this" {}
data "aws_partition" "this" {}
data "aws_availability_zones" "up" {
  state = "available"
}

locals {
  tags      = merge({ app = "noemr" }, var.tags)
  account   = data.aws_caller_identity.this.account_id
  partition = data.aws_partition.this.partition
  azs       = slice(data.aws_availability_zones.up.names, 0, 2)

  # The role the services and the migration sign in to the database as;
  # deploy/sql/service-role.sql creates it with rds_iam
  db_user = "noemr_service"

  registry = "${local.account}.dkr.ecr.${var.region}.amazonaws.com"
  image    = { for s in ["api", "mcp-server", "processor", "dispatcher", "migrate"] : s => "${aws_ecr_repository.images[s].repository_url}:${var.image_tag}" }
  postgres = "public.ecr.aws/docker/library/postgres:16"

  database_url = "postgres://${local.db_user}@${aws_db_instance.db.address}:${aws_db_instance.db.port}/noemr?sslmode=require"

  # Settings every service and the migration get
  env = merge({
    ENVIRONMENT           = "production"
    AWS_REGION            = var.region
    BUS_PROVIDER          = "postgres"
    DATABASE_URL          = local.database_url
    DB_AUTH               = "aws-iam"
    DB_MAX_OPEN_CONNS     = tostring(var.db_pool_size)
    DB_MAX_IDLE_CONNS     = "1"
    VAULT_PROVIDER        = "awskms"
    VAULT_DEFAULT_KEK     = "awskms://${aws_kms_key.platform.arn}"
    STORAGE_BACKEND       = "s3"
    STORAGE_BUCKET        = aws_s3_bucket.sources.bucket
    STORAGE_S3_REGION     = var.region
    NOEMR_OIDC_ISSUERS    = var.oidc_issuers
    WEBHOOK_ALLOW_PRIVATE = "false"
    AI_PRIMARY_PROVIDER   = var.ai_provider
    },
    var.ai_model == "" ? {} : { (var.ai_provider == "claude" ? "CLAUDE_MODEL" : "OPENAI_MODEL") = var.ai_model },
    var.openai_base_url == "" ? {} : { OPENAI_BASE_URL = var.openai_base_url },
  )
  model_key_setting = var.ai_provider == "claude" ? "CLAUDE_API_KEY" : "OPENAI_API_KEY"

  services = {
    api = {
      image   = local.image["api"], host = var.api_host
      env     = { SERVICE_NAME = "api", API_PORT = "8080" }
      secrets = { ADMIN_TOKENS = aws_secretsmanager_secret.admin_tokens.arn }
    }
    mcp = {
      image   = local.image["mcp-server"], host = var.mcp_host
      env     = { SERVICE_NAME = "mcp-server", MCP_PORT = "8080", NOEMR_MCP_PUBLIC_URL = "https://${var.mcp_host}/mcp" }
      secrets = {}
    }
    processor = {
      image   = local.image["processor"], host = ""
      env     = { SERVICE_NAME = "processor" }
      secrets = { (local.model_key_setting) = aws_secretsmanager_secret.model_api_key.arn }
    }
    dispatcher = {
      image   = local.image["dispatcher"], host = ""
      env     = { SERVICE_NAME = "dispatcher" }
      secrets = {}
    }
  }
  public = { for k, v in local.services : k => v if v.host != "" }

  # Where every task runs
  task_subnets   = var.nat_gateway ? aws_subnet.private[*].id : aws_subnet.public[*].id
  task_public_ip = !var.nat_gateway

  # Secrets Manager secrets are read at task start into the environment
  container = { for k, v in local.services : k => {
    name                   = k
    image                  = v.image
    essential              = true
    readonlyRootFilesystem = true
    linuxParameters        = { initProcessEnabled = true, capabilities = { drop = ["ALL"] } }
    portMappings           = v.host == "" ? [] : [{ containerPort = 8080, protocol = "tcp" }]
    environment            = [for n, val in merge(local.env, v.env) : { name = n, value = val }]
    secrets                = [for n, arn in v.secrets : { name = n, valueFrom = arn }]
    logConfiguration       = local.logs[k]
  } }

  logs = { for k in ["api", "mcp", "processor", "dispatcher", "migrate", "db-setup"] : k => {
    logDriver = "awslogs"
    options = {
      awslogs-group         = aws_cloudwatch_log_group.svc[k].name
      awslogs-region        = var.region
      awslogs-stream-prefix = k
    }
  } }

  certificate_arn = var.certificate_arn != "" ? var.certificate_arn : try(aws_acm_certificate_validation.hosts[0].certificate_arn, "")
}

# ---------------------------------------------------------------- network

resource "aws_vpc" "this" {
  cidr_block           = var.vpc_cidr
  enable_dns_hostnames = true
  enable_dns_support   = true
  tags                 = { Name = var.name }
}

resource "aws_internet_gateway" "this" {
  vpc_id = aws_vpc.this.id
}

# The load balancer, and the tasks unless nat_gateway is set
resource "aws_subnet" "public" {
  count                   = length(local.azs)
  vpc_id                  = aws_vpc.this.id
  availability_zone       = local.azs[count.index]
  cidr_block              = cidrsubnet(var.vpc_cidr, 8, count.index)
  map_public_ip_on_launch = false
  tags                    = { Name = "${var.name}-public-${local.azs[count.index]}" }
}

# The database, and the tasks when nat_gateway is set
resource "aws_subnet" "private" {
  count             = length(local.azs)
  vpc_id            = aws_vpc.this.id
  availability_zone = local.azs[count.index]
  cidr_block        = cidrsubnet(var.vpc_cidr, 8, 10 + count.index)
  tags              = { Name = "${var.name}-private-${local.azs[count.index]}" }
}

resource "aws_route_table" "public" {
  vpc_id = aws_vpc.this.id
  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.this.id
  }
  tags = { Name = "${var.name}-public" }
}

resource "aws_route_table_association" "public" {
  count          = length(local.azs)
  subnet_id      = aws_subnet.public[count.index].id
  route_table_id = aws_route_table.public.id
}

resource "aws_eip" "nat" {
  count  = var.nat_gateway ? 1 : 0
  domain = "vpc"
}

resource "aws_nat_gateway" "this" {
  count         = var.nat_gateway ? 1 : 0
  allocation_id = aws_eip.nat[0].id
  subnet_id     = aws_subnet.public[0].id
  depends_on    = [aws_internet_gateway.this]
}

resource "aws_route_table" "private" {
  vpc_id = aws_vpc.this.id
  dynamic "route" {
    for_each = aws_nat_gateway.this
    content {
      cidr_block     = "0.0.0.0/0"
      nat_gateway_id = route.value.id
    }
  }
  tags = { Name = "${var.name}-private" }
}

resource "aws_route_table_association" "private" {
  count          = length(local.azs)
  subnet_id      = aws_subnet.private[count.index].id
  route_table_id = aws_route_table.private.id
}

# S3 traffic stays in AWS's network, at no charge
resource "aws_vpc_endpoint" "s3" {
  vpc_id            = aws_vpc.this.id
  service_name      = "com.amazonaws.${var.region}.s3"
  vpc_endpoint_type = "Gateway"
  route_table_ids   = [aws_route_table.public.id, aws_route_table.private.id]
}

resource "aws_security_group" "alb" {
  name        = "${var.name}-alb"
  description = "NoEMR load balancer"
  vpc_id      = aws_vpc.this.id
}

resource "aws_vpc_security_group_ingress_rule" "alb" {
  for_each          = toset(["80", "443"])
  security_group_id = aws_security_group.alb.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = tonumber(each.value)
  to_port           = tonumber(each.value)
}

resource "aws_vpc_security_group_egress_rule" "alb" {
  security_group_id            = aws_security_group.alb.id
  referenced_security_group_id = aws_security_group.tasks.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8080
}

# Tasks: only the load balancer reaches them; they reach the database, AWS
# APIs, the model and webhook receivers
resource "aws_security_group" "tasks" {
  name        = "${var.name}-tasks"
  description = "NoEMR tasks"
  vpc_id      = aws_vpc.this.id
}

resource "aws_vpc_security_group_ingress_rule" "tasks" {
  security_group_id            = aws_security_group.tasks.id
  referenced_security_group_id = aws_security_group.alb.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8080
}

resource "aws_vpc_security_group_egress_rule" "tasks" {
  security_group_id = aws_security_group.tasks.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "-1"
}

resource "aws_security_group" "db" {
  name        = "${var.name}-db"
  description = "NoEMR database"
  vpc_id      = aws_vpc.this.id
}

resource "aws_vpc_security_group_ingress_rule" "db" {
  security_group_id            = aws_security_group.db.id
  referenced_security_group_id = aws_security_group.tasks.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

# ---------------------------------------------------------------- key

resource "aws_kms_key" "platform" {
  description             = "NoEMR platform: wraps every tenant's data keys"
  enable_key_rotation     = true
  rotation_period_in_days = 90 # old versions still decrypt
  deletion_window_in_days = 30
  # Deleting this key crypto-shreds every tenant on it
  lifecycle {
    prevent_destroy = true
  }
}

resource "aws_kms_alias" "platform" {
  name          = "alias/${var.name}-platform"
  target_key_id = aws_kms_key.platform.key_id
}

# ---------------------------------------------------------------- originals

resource "random_id" "suffix" {
  byte_length = 4
}

# Unversioned: removing a document or erasing a record must not leave
# copies behind. Objects are sealed by the vault before they are written.
resource "aws_s3_bucket" "sources" {
  bucket = "${var.name}-sources-${random_id.suffix.hex}"
}

resource "aws_s3_bucket_public_access_block" "sources" {
  bucket                  = aws_s3_bucket.sources.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_ownership_controls" "sources" {
  bucket = aws_s3_bucket.sources.id
  rule {
    object_ownership = "BucketOwnerEnforced"
  }
}

resource "aws_s3_bucket_server_side_encryption_configuration" "sources" {
  bucket = aws_s3_bucket.sources.id
  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "AES256"
    }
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

resource "aws_s3_bucket_policy" "sources" {
  bucket = aws_s3_bucket.sources.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Sid       = "TLSOnly"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:*"
      Resource  = [aws_s3_bucket.sources.arn, "${aws_s3_bucket.sources.arn}/*"]
      Condition = { Bool = { "aws:SecureTransport" = "false" } }
    }]
  })
  depends_on = [aws_s3_bucket_public_access_block.sources]
}

# ---------------------------------------------------------------- database

resource "aws_db_subnet_group" "db" {
  name       = var.name
  subnet_ids = aws_subnet.private[*].id
}

resource "aws_db_parameter_group" "db" {
  name   = "${var.name}-postgres16"
  family = "postgres16"
  parameter {
    name  = "rds.force_ssl"
    value = "1"
  }
}

# The admin user, noemr_owner, is used only by the setup task; RDS keeps its
# password in Secrets Manager, out of the Terraform state
resource "aws_db_instance" "db" {
  identifier                          = "${var.name}-${random_id.suffix.hex}"
  engine                              = "postgres"
  engine_version                      = "16"
  instance_class                      = var.db_instance_class
  allocated_storage                   = var.db_storage_gb
  max_allocated_storage               = var.db_storage_gb * 10
  storage_type                        = "gp3"
  storage_encrypted                   = true
  db_name                             = "noemr"
  username                            = "noemr_owner"
  manage_master_user_password         = true
  iam_database_authentication_enabled = true
  db_subnet_group_name                = aws_db_subnet_group.db.name
  parameter_group_name                = aws_db_parameter_group.db.name
  vpc_security_group_ids              = [aws_security_group.db.id]
  publicly_accessible                 = false
  multi_az                            = var.db_multi_az
  backup_retention_period             = 7
  backup_window                       = "03:00-04:00"
  copy_tags_to_snapshot               = true
  auto_minor_version_upgrade          = true
  deletion_protection                 = var.deletion_protection
  skip_final_snapshot                 = false
  final_snapshot_identifier           = "${var.name}-${random_id.suffix.hex}-final"
}

# ---------------------------------------------------------------- secrets

# Values are added by deploy.sh, not Terraform, so they stay out of its state
resource "aws_secretsmanager_secret" "admin_tokens" {
  name                    = "${var.name}/admin-tokens"
  recovery_window_in_days = 7
}

resource "aws_secretsmanager_secret" "model_api_key" {
  name                    = "${var.name}/model-api-key"
  recovery_window_in_days = 7
}

# ---------------------------------------------------------------- images

resource "aws_ecr_repository" "images" {
  for_each             = toset(["api", "mcp-server", "processor", "dispatcher", "migrate"])
  name                 = "${var.name}/platform-${each.value}"
  image_tag_mutability = "MUTABLE"
  image_scanning_configuration {
    scan_on_push = true
  }
}

resource "aws_ecr_lifecycle_policy" "images" {
  for_each   = aws_ecr_repository.images
  repository = each.value.name
  policy = jsonencode({
    rules = [{
      rulePriority = 1
      description  = "Keep the last 30 images"
      selection    = { tagStatus = "any", countType = "imageCountMoreThan", countNumber = 30 }
      action       = { type = "expire" }
    }]
  })
}

# ---------------------------------------------------------------- identity

data "aws_iam_policy_document" "ecs_tasks" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["ecs-tasks.amazonaws.com"]
    }
  }
}

# Every service and the migration run with this role: they sign in as one
# database role, which owns the tables
resource "aws_iam_role" "platform" {
  name               = "${var.name}-platform"
  assume_role_policy = data.aws_iam_policy_document.ecs_tasks.json
}

data "aws_iam_policy_document" "platform" {
  statement {
    sid       = "Originals"
    actions   = ["s3:GetObject", "s3:PutObject", "s3:DeleteObject"]
    resources = ["${aws_s3_bucket.sources.arn}/*"]
  }
  statement {
    sid       = "ListOriginals"
    actions   = ["s3:ListBucket"]
    resources = [aws_s3_bucket.sources.arn]
  }
  statement {
    sid       = "Vault"
    actions   = ["kms:Encrypt", "kms:Decrypt"]
    resources = [aws_kms_key.platform.arn]
  }
  statement {
    sid       = "Database"
    actions   = ["rds-db:connect"]
    resources = ["arn:${local.partition}:rds-db:${var.region}:${local.account}:dbuser:${aws_db_instance.db.resource_id}/${local.db_user}"]
  }
}

resource "aws_iam_role_policy" "platform" {
  role   = aws_iam_role.platform.id
  policy = data.aws_iam_policy_document.platform.json
}

# ECS pulls images, writes logs and reads secrets with an execution role. The
# services' role reads their two secrets; the setup task's role alone reads
# the database admin password.
resource "aws_iam_role" "execution" {
  for_each           = toset(["services", "setup"])
  name               = "${var.name}-${each.value}-execution"
  assume_role_policy = data.aws_iam_policy_document.ecs_tasks.json
}

resource "aws_iam_role_policy_attachment" "execution" {
  for_each   = aws_iam_role.execution
  role       = each.value.name
  policy_arn = "arn:${local.partition}:iam::aws:policy/service-role/AmazonECSTaskExecutionRolePolicy"
}

resource "aws_iam_role_policy" "execution_secrets" {
  for_each = {
    services = [aws_secretsmanager_secret.admin_tokens.arn, aws_secretsmanager_secret.model_api_key.arn]
    setup    = [aws_db_instance.db.master_user_secret[0].secret_arn]
  }
  role = aws_iam_role.execution[each.key].id
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = [{ Effect = "Allow", Action = "secretsmanager:GetSecretValue", Resource = each.value }]
  })
}

# ---------------------------------------------------------------- logs

# The platform keeps clinical content out of its logs
resource "aws_cloudwatch_log_group" "svc" {
  for_each          = toset(["api", "mcp", "processor", "dispatcher", "migrate", "db-setup"])
  name              = "/ecs/${var.name}/${each.value}"
  retention_in_days = var.log_retention_days
}

# ---------------------------------------------------------------- tasks

resource "aws_ecs_cluster" "this" {
  name = var.name
}

resource "aws_ecs_task_definition" "svc" {
  for_each                 = local.services
  family                   = "${var.name}-${each.key}"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = var.tasks[each.key].cpu
  memory                   = var.tasks[each.key].memory
  execution_role_arn       = aws_iam_role.execution["services"].arn
  task_role_arn            = aws_iam_role.platform.arn
  runtime_platform {
    operating_system_family = "LINUX"
    cpu_architecture        = "ARM64"
  }
  container_definitions = jsonencode([local.container[each.key]])
}

resource "aws_ecs_task_definition" "migrate" {
  family                   = "${var.name}-migrate"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = 256
  memory                   = 512
  execution_role_arn       = aws_iam_role.execution["services"].arn
  task_role_arn            = aws_iam_role.platform.arn
  runtime_platform {
    operating_system_family = "LINUX"
    cpu_architecture        = "ARM64"
  }
  container_definitions = jsonencode([{
    name                   = "migrate"
    image                  = local.image["migrate"]
    essential              = true
    command                = ["up"]
    readonlyRootFilesystem = true
    environment            = [for n, val in merge(local.env, { SERVICE_NAME = "migrate" }) : { name = n, value = val }]
    logConfiguration       = local.logs["migrate"]
  }])
}

# One-time role setup (deploy/sql/service-role.sql) as the admin user; it
# changes nothing when run again
resource "aws_ecs_task_definition" "db_setup" {
  family                   = "${var.name}-db-setup"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = 256
  memory                   = 512
  execution_role_arn       = aws_iam_role.execution["setup"].arn
  runtime_platform {
    operating_system_family = "LINUX"
    cpu_architecture        = "ARM64"
  }
  container_definitions = jsonencode([{
    name      = "db-setup"
    image     = local.postgres
    essential = true
    command   = ["/bin/sh", "-c", "printf '%s' \"$SETUP_SQL\" | psql -v service_role=\"$SERVICE_ROLE\" -v rds=1 -f -"]
    environment = [
      { name = "SETUP_SQL", value = file("${path.module}/../sql/service-role.sql") },
      { name = "SERVICE_ROLE", value = local.db_user },
      { name = "PGHOST", value = aws_db_instance.db.address },
      { name = "PGPORT", value = tostring(aws_db_instance.db.port) },
      { name = "PGDATABASE", value = aws_db_instance.db.db_name },
      { name = "PGSSLMODE", value = "require" },
    ]
    secrets = [
      { name = "PGUSER", valueFrom = "${aws_db_instance.db.master_user_secret[0].secret_arn}:username::" },
      { name = "PGPASSWORD", valueFrom = "${aws_db_instance.db.master_user_secret[0].secret_arn}:password::" },
    ]
    logConfiguration = local.logs["db-setup"]
  }])
}

# Each deploy (a new image tag) sets up the roles and migrates before the
# services change. Needs the aws CLI, signed in, where Terraform runs.
resource "terraform_data" "migrated" {
  triggers_replace = [var.image_tag, aws_ecs_task_definition.migrate.arn, aws_ecs_task_definition.db_setup.arn]
  provisioner "local-exec" {
    command = "${path.module}/run-task.sh ${aws_ecs_task_definition.db_setup.arn} && ${path.module}/run-task.sh ${aws_ecs_task_definition.migrate.arn}"
    environment = {
      AWS_REGION       = var.region
      CLUSTER          = aws_ecs_cluster.this.name
      SUBNETS          = join(",", local.task_subnets)
      SECURITY_GROUP   = aws_security_group.tasks.id
      ASSIGN_PUBLIC_IP = local.task_public_ip ? "ENABLED" : "DISABLED"
    }
  }
  depends_on = [
    aws_iam_role_policy.platform, aws_iam_role_policy.execution_secrets,
    aws_route_table_association.public, aws_route_table_association.private,
    aws_vpc_security_group_ingress_rule.db, aws_vpc_security_group_egress_rule.tasks,
  ]
}

# ---------------------------------------------------------------- load balancer

resource "aws_lb" "this" {
  name                       = var.name
  load_balancer_type         = "application"
  subnets                    = aws_subnet.public[*].id
  security_groups            = [aws_security_group.alb.id]
  idle_timeout               = 300 # uploads and MCP streams
  drop_invalid_header_fields = true
}

resource "aws_lb_target_group" "svc" {
  for_each             = local.public
  name                 = "${var.name}-${each.key}"
  port                 = 8080
  protocol             = "HTTP"
  target_type          = "ip"
  vpc_id               = aws_vpc.this.id
  deregistration_delay = 30
  health_check {
    path                = "/health"
    matcher             = "200"
    interval            = 15
    healthy_threshold   = 2
    unhealthy_threshold = 3
  }
}

resource "aws_lb_listener" "http" {
  load_balancer_arn = aws_lb.this.arn
  port              = 80
  protocol          = "HTTP"
  default_action {
    type = "redirect"
    redirect {
      protocol    = "HTTPS"
      port        = "443"
      status_code = "HTTP_301"
    }
  }
}

resource "aws_lb_listener" "https" {
  load_balancer_arn = aws_lb.this.arn
  port              = 443
  protocol          = "HTTPS"
  ssl_policy        = "ELBSecurityPolicy-TLS13-1-2-2021-06"
  certificate_arn   = local.certificate_arn
  default_action {
    type = "fixed-response"
    fixed_response {
      content_type = "text/plain"
      status_code  = "404"
    }
  }
  lifecycle {
    precondition {
      condition     = var.certificate_arn != "" || var.route53_zone_id != ""
      error_message = "Set certificate_arn, or route53_zone_id to have a certificate requested."
    }
  }
}

resource "aws_lb_listener_rule" "svc" {
  for_each     = local.public
  listener_arn = aws_lb_listener.https.arn
  priority     = each.key == "api" ? 10 : 20
  action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.svc[each.key].arn
  }
  condition {
    host_header {
      values = [each.value.host]
    }
  }
}

# ---------------------------------------------------------------- hosts

resource "aws_acm_certificate" "hosts" {
  count                     = var.certificate_arn == "" && var.route53_zone_id != "" ? 1 : 0
  domain_name               = var.api_host
  subject_alternative_names = [var.mcp_host]
  validation_method         = "DNS"
  lifecycle {
    create_before_destroy = true
  }
}

resource "aws_route53_record" "validation" {
  for_each = length(aws_acm_certificate.hosts) == 0 ? {} : {
    for o in aws_acm_certificate.hosts[0].domain_validation_options : o.domain_name => o
  }
  zone_id         = var.route53_zone_id
  name            = each.value.resource_record_name
  type            = each.value.resource_record_type
  records         = [each.value.resource_record_value]
  ttl             = 300
  allow_overwrite = true
}

resource "aws_acm_certificate_validation" "hosts" {
  count                   = length(aws_acm_certificate.hosts)
  certificate_arn         = aws_acm_certificate.hosts[0].arn
  validation_record_fqdns = [for r in aws_route53_record.validation : r.fqdn]
}

resource "aws_route53_record" "hosts" {
  for_each = var.route53_zone_id == "" ? {} : local.public
  zone_id  = var.route53_zone_id
  name     = each.value.host
  type     = "A"
  alias {
    name                   = aws_lb.this.dns_name
    zone_id                = aws_lb.this.zone_id
    evaluate_target_health = false
  }
}

# ---------------------------------------------------------------- services

# The api and the MCP server, behind the load balancer
resource "aws_ecs_service" "web" {
  for_each                           = local.public
  name                               = each.key
  cluster                            = aws_ecs_cluster.this.id
  task_definition                    = aws_ecs_task_definition.svc[each.key].arn
  desired_count                      = var.tasks[each.key].min
  launch_type                        = "FARGATE"
  platform_version                   = "LATEST"
  deployment_minimum_healthy_percent = 100
  deployment_maximum_percent         = 200
  health_check_grace_period_seconds  = 30
  propagate_tags                     = "SERVICE"
  deployment_circuit_breaker {
    enable   = true
    rollback = true
  }
  network_configuration {
    subnets          = local.task_subnets
    security_groups  = [aws_security_group.tasks.id]
    assign_public_ip = local.task_public_ip
  }
  load_balancer {
    target_group_arn = aws_lb_target_group.svc[each.key].arn
    container_name   = each.key
    container_port   = 8080
  }
  # The count belongs to autoscaling once created
  lifecycle {
    ignore_changes = [desired_count]
  }
  depends_on = [terraform_data.migrated, aws_lb_listener_rule.svc, aws_iam_role_policy_attachment.execution]
}

# The processor and the dispatcher work in a loop and take no requests
resource "aws_ecs_service" "worker" {
  for_each                           = { for k, v in local.services : k => v if v.host == "" }
  name                               = each.key
  cluster                            = aws_ecs_cluster.this.id
  task_definition                    = aws_ecs_task_definition.svc[each.key].arn
  desired_count                      = var.tasks[each.key].min
  launch_type                        = "FARGATE"
  platform_version                   = "LATEST"
  deployment_minimum_healthy_percent = 100
  deployment_maximum_percent         = 200
  propagate_tags                     = "SERVICE"
  deployment_circuit_breaker {
    enable   = true
    rollback = true
  }
  network_configuration {
    subnets          = local.task_subnets
    security_groups  = [aws_security_group.tasks.id]
    assign_public_ip = local.task_public_ip
  }
  depends_on = [terraform_data.migrated, aws_iam_role_policy_attachment.execution]
}

resource "aws_appautoscaling_target" "svc" {
  for_each           = local.public
  service_namespace  = "ecs"
  resource_id        = "service/${aws_ecs_cluster.this.name}/${aws_ecs_service.web[each.key].name}"
  scalable_dimension = "ecs:service:DesiredCount"
  min_capacity       = var.tasks[each.key].min
  max_capacity       = var.tasks[each.key].max
}

resource "aws_appautoscaling_policy" "svc" {
  for_each           = local.public
  name               = "${var.name}-${each.key}-cpu"
  policy_type        = "TargetTrackingScaling"
  service_namespace  = aws_appautoscaling_target.svc[each.key].service_namespace
  resource_id        = aws_appautoscaling_target.svc[each.key].resource_id
  scalable_dimension = aws_appautoscaling_target.svc[each.key].scalable_dimension
  target_tracking_scaling_policy_configuration {
    target_value       = 60
    scale_in_cooldown  = 300
    scale_out_cooldown = 60
    predefined_metric_specification {
      predefined_metric_type = "ECSServiceAverageCPUUtilization"
    }
  }
}
