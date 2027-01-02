variable "region" {
  description = "AWS region for everything"
  type        = string
  default     = "us-east-1"
}

variable "name" {
  description = "Prefix of every resource name"
  type        = string
  default     = "noemr"
}

variable "image_tag" {
  description = "Tag of the platform images in ECR (deploy.sh sets it)"
  type        = string
}

variable "tags" {
  type    = map(string)
  default = {}
}

# ---------------------------------------------------------------- hosts

variable "api_host" {
  description = "Host name of the API, e.g. api.example.org; share links open here"
  type        = string
}

variable "mcp_host" {
  description = "Host name of the MCP server, e.g. mcp.example.org"
  type        = string
}

variable "certificate_arn" {
  description = "ACM certificate covering api_host and mcp_host. Empty: one is requested and validated in route53_zone_id."
  type        = string
  default     = ""
}

variable "route53_zone_id" {
  description = "Route 53 hosted zone of the two hosts: their records (and the certificate, if none is given) are created there. Empty: point the hosts at alb_dns_name yourself."
  type        = string
  default     = ""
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

# ---------------------------------------------------------------- network

variable "vpc_cidr" {
  type    = string
  default = "10.20.0.0/16"
}

variable "nat_gateway" {
  description = "Run the tasks in private subnets behind a NAT gateway (about $35 a month more). false: they run in public subnets with public IPs, and their security group admits only the load balancer."
  type        = bool
  default     = false
}

# ---------------------------------------------------------------- database

variable "db_instance_class" {
  description = "RDS instance class. db.t4g.micro is the cheapest; db.t4g.small or larger for real use."
  type        = string
  default     = "db.t4g.micro"
}

variable "db_storage_gb" {
  description = "Initial storage; it grows on its own up to ten times this"
  type        = number
  default     = 20
}

variable "db_pool_size" {
  description = "DB_MAX_OPEN_CONNS for each pool of each task. The default task limits use up to about 65 connections."
  type        = number
  default     = 3
}

variable "db_multi_az" {
  description = "A standby in a second availability zone (about twice the database cost)"
  type        = bool
  default     = false
}

variable "deletion_protection" {
  description = "Refuse to delete the database; a final snapshot is taken either way"
  type        = bool
  default     = true
}

variable "log_retention_days" {
  type    = number
  default = 30
}

# ---------------------------------------------------------------- scale

variable "tasks" {
  description = "Fargate size (CPU units, MiB) and task counts of each service. api and mcp scale on CPU between min and max; the workers run min tasks."
  type = map(object({
    cpu    = number
    memory = number
    min    = number
    max    = number
  }))
  default = {
    api        = { cpu = 256, memory = 512, min = 1, max = 3 }
    mcp        = { cpu = 256, memory = 512, min = 1, max = 2 }
    processor  = { cpu = 512, memory = 1024, min = 1, max = 1 }
    dispatcher = { cpu = 256, memory = 512, min = 1, max = 1 }
  }
  validation {
    condition     = length(setsubtract(["api", "mcp", "processor", "dispatcher"], keys(var.tasks))) == 0
    error_message = "tasks needs api, mcp, processor and dispatcher."
  }
}
