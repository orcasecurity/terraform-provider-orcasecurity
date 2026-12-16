resource "orcasecurity_workflow" "critical_alerts" {
  name = "Critical alerts (workflow)"

  trigger = {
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

  start = "slack"
  steps = [
    {
      id   = "slack"
      next = "jira"
      integration_action = {
        slack_template = { external_config_id = var.slack_config_id }
      }
    },
    {
      id   = "jira"
      next = "datadog"
      integration_action = {
        jira_cloud_template = { external_config_id = var.jira_config_id, parent_issue = "SEC-1" }
      }
    },
    {
      id   = "datadog"
      next = "email"
      integration_action = {
        datadog_template = { external_config_id = var.datadog_config_id, type = "EVENT" }
      }
    },
    {
      id   = "email"
      next = "snooze"
      integration_action = {
        email_template = { email = ["secops@example.com"], multi_alerts = true }
      }
    },
    {
      id   = "snooze"
      next = "end"
      change_state_action = {
        snooze_template = { days = 7, reason = "Reviewed" }
      }
    },
    {
      id  = "end"
      end = {}
    },
  ]
}
