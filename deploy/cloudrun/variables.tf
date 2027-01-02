variable "project_id" {
  description = "Google Cloud project"
  type        = string
}

variable "region" {
  description = "Region for Cloud Run, Cloud SQL, the bucket and the key"
  type        = string
  default     = "us-central1"
}

variable "name" {
  description = "Prefix of every resource name"
  type        = string
  default     = "noemr"
}

variable "image_tag" {
  description = "Tag of the platform images in Artifact Registry (deploy.sh sets it)"
  type        = string
}

variable "labels" {
  type    = map(string)
  default = {}
}

# ---------------------------------------------------------------- sign-in and model

variable "oidc_issuers" {
  description = "NOEMR_OIDC_ISSUERS: issuer_url|audience, comma-separated (docs/deploy/SIGN_IN.md); empty for API keys only"
  type        = string
  default     = ""
}

variable "ai_provider" {
  description = "claude, or openai for any OpenAI-compatible server (set openai_base_url)"
  type        = string
  default     = "claude"
  validation {
    condition     = contains(["claude", "openai"], var.ai_provider)
    error_message = "ai_provider must be claude or openai."
  }
}

variable "ai_model" {
  description = "Model name (CLAUDE_MODEL or OPENAI_MODEL); empty for the platform's default"
  type        = string
  default     = ""
}

variable "openai_base_url" {
  description = "OPENAI_BASE_URL for ai_provider = openai"
  type        = string
  default     = ""
}

# ---------------------------------------------------------------- database

variable "db_tier" {
  description = "Cloud SQL machine type. db-f1-micro is the cheapest (shared core, no SLA); db-g1-small or db-custom-1-3840 for real use."
  type        = string
  default     = "db-f1-micro"
}

variable "db_max_connections" {
  description = "PostgreSQL max_connections. Every instance of every service opens up to three pools of db_pool_size."
  type        = number
  default     = 50
}

variable "db_pool_size" {
  description = "DB_MAX_OPEN_CONNS for each pool of each instance. The default instance limits use up to about 40 connections."
  type        = number
  default     = 2
}

variable "db_high_availability" {
  description = "A standby in a second zone (about twice the database cost)"
  type        = bool
  default     = false
}

variable "deletion_protection" {
  description = "Refuse to destroy the database"
  type        = bool
  default     = true
}

variable "subnet_cidr" {
  description = "Subnet the services reach Cloud SQL from (Direct VPC egress; /26 or larger)"
  type        = string
  default     = "10.8.0.0/24"
}

# ---------------------------------------------------------------- scale

variable "max_instances" {
  description = "Most instances of each service; every service scales to zero"
  type = object({
    api        = number
    mcp        = number
    processor  = number
    dispatcher = number
  })
  default = { api = 3, mcp = 2, processor = 2, dispatcher = 1 }
}
