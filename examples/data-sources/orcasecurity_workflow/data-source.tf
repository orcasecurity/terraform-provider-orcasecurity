data "orcasecurity_workflow" "by_name" {
  name = "Notify Slack about open alerts"
}

output "workflow_version" {
  description = "Version of the workflow definition."
  value       = data.orcasecurity_workflow.by_name.version
}
