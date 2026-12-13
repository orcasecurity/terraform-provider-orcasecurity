resource "orcasecurity_automation_v2" "critical_alerts" {
  name = "Critical alerts"

  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type   = "object_set"
      with = {
        type     = "operation"
        operator = "and"
        values = [
          { key = "Status", type = "str", operator = "in", values = ["open"] },
        ]
      }
    })
  }

  slack_template      = { external_config_id = var.slack_config_id }
  jira_cloud_template = { external_config_id = var.jira_config_id, parent_issue = "SEC-1" }
  datadog_template    = { external_config_id = var.datadog_config_id, type = "EVENT" }
  email_template      = { email = ["secops@example.com"], multi_alerts = true }
  snooze_template     = { days = 7, reason = "Reviewed" }
}
