variable "name" {
  description = "Prefix for every resource"
  type        = string
  default     = "noemr"
}

variable "region" {
  description = "AWS region"
  type        = string
}

variable "tags" {
  description = "Tags on every resource"
  type        = map(string)
  default     = {}
}

# The EKS cluster the Helm chart runs in (IRSA)
variable "eks_oidc_provider_arn" {
  description = "ARN of the cluster's IAM OIDC provider (aws_iam_openid_connect_provider)"
  type        = string
}

variable "eks_oidc_issuer" {
  description = "The cluster's OIDC issuer without https://, e.g. oidc.eks.eu-west-1.amazonaws.com/id/ABC123"
  type        = string
}

variable "namespace" {
  description = "Kubernetes namespace of the Helm release"
  type        = string
  default     = "noemr"
}

variable "service_account" {
  description = "Kubernetes service account the chart uses (release name + -noemr by default)"
  type        = string
  default     = "noemr"
}

# PostgreSQL. Set create_database = false to bring your own.
variable "create_database" {
  type    = bool
  default = true
}

variable "vpc_id" {
  description = "VPC of the database (create_database)"
  type        = string
  default     = ""
}

variable "db_subnet_ids" {
  description = "Private subnets for the database (create_database)"
  type        = list(string)
  default     = []
}

variable "db_client_security_group_ids" {
  description = "Security groups allowed to reach the database: the EKS nodes' or pods'"
  type        = list(string)
  default     = []
}

variable "db_instance_class" {
  type    = string
  default = "db.t4g.medium"
}

variable "db_allocated_storage" {
  type    = number
  default = 50
}

variable "deletion_protection" {
  description = "Protect the database and key from deletion"
  type        = bool
  default     = true
}

variable "db_iam_auth" {
  description = "Services sign in to RDS with IAM tokens (DB_AUTH=aws-iam) instead of a password"
  type        = bool
  default     = true
}

variable "db_service_role" {
  description = "Database role the services sign in as with IAM (created by deploy/sql/service-role.sql)"
  type        = string
  default     = "noemr_service"
}
