# Workflows that send to Slack (action type 2) or Jira Cloud (action type 10).
data "orcasecurity_workflows" "chat_and_tickets" {
  actions = [2, 10]
  search  = "alerts"
}

output "workflow_names" {
  description = "Names of the matching workflows, in evaluation order."
  value       = [for w in data.orcasecurity_workflows.chat_and_tickets.workflows : w.name]
}
