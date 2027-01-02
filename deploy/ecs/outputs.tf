output "api_url" {
  description = "The API; share links open at <api_url>/s/<id>"
  value       = "https://${var.api_host}"
}

output "mcp_url" {
  description = "The MCP endpoint for agents"
  value       = "https://${var.mcp_host}/mcp"
}

output "alb_dns_name" {
  description = "Point api_host and mcp_host here (CNAME) when route53_zone_id is empty"
  value       = aws_lb.this.dns_name
}

output "registry" {
  description = "Where deploy.sh pushes the images"
  value       = "${local.registry}/${var.name}"
}

output "database_endpoint" {
  value = aws_db_instance.db.endpoint
}

output "secrets" {
  description = "Secrets Manager secrets deploy.sh fills"
  value = {
    admin_tokens  = aws_secretsmanager_secret.admin_tokens.name
    model_api_key = aws_secretsmanager_secret.model_api_key.name
  }
}

output "cluster" {
  value = aws_ecs_cluster.this.name
}
