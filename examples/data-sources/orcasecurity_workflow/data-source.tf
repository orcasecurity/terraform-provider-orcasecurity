data "orcasecurity_workflow" "by_name" {
  name = "Notify Slack about open alerts"
}

output "workflow_version" {
  value = data.orcasecurity_workflow.by_name.version
}
