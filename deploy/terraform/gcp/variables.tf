variable "project_id" {
  type = string
}

variable "region" {
  description = "Region of the key, bucket and database"
  type        = string
}

variable "name" {
  description = "Prefix for every resource"
  type        = string
  default     = "noemr"
}

variable "labels" {
  type    = map(string)
  default = {}
}

# The GKE cluster the Helm chart runs in (Workload Identity)
variable "namespace" {
  description = "Kubernetes namespace of the Helm release"
  type        = string
  default     = "noemr"
}

variable "service_account" {
  description = "Kubernetes service account the chart uses"
  type        = string
  default     = "noemr"
}

# PostgreSQL (Cloud SQL, private IP). Set create_database = false to bring your own.
variable "create_database" {
  type    = bool
  default = true
}

variable "network" {
  description = "VPC self link for the database's private IP (needs private services access)"
  type        = string
  default     = ""
}

variable "db_tier" {
  type    = string
  default = "db-custom-2-7680"
}

variable "deletion_protection" {
  type    = bool
  default = true
}
