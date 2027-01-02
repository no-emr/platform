output "api_url" {
  description = "The API; share links open at <api_url>/s/<id>"
  value       = local.url.api
}

output "mcp_url" {
  description = "The MCP endpoint for agents"
  value       = "${local.url.mcp}/mcp"
}

output "registry" {
  description = "Where deploy.sh pushes the images"
  value       = local.registry
}

output "database_instance" {
  value = google_sql_database_instance.db.connection_name
}

output "secrets" {
  description = "Secret Manager secrets deploy.sh fills"
  value = {
    admin_tokens  = google_secret_manager_secret.admin_tokens.secret_id
    model_api_key = google_secret_manager_secret.model_api_key.secret_id
  }
}

output "service_account" {
  value = local.sa
}
