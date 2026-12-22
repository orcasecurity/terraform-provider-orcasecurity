variable "slack_config_id" {
  type        = string
  description = "ID of the Slack external service config."
}

variable "jira_config_id" {
  type        = string
  description = "ID of the Jira Cloud external service config."
}

resource "orcasecurity_workflow" "route_by_severity" {
  name = "Route alerts by severity"

  trigger = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type   = "object_set"
      with   = { key = "Status", type = "str", operator = "in", values = ["open"] }
    })
  }

  start = "route"
  steps = [
    {
      id = "route"
      switch = {
        cases = [
          {
            name = "Critical"
            query = jsonencode({
              models = ["Alert"]
              type   = "object_set"
              with   = { key = "RiskLevel", type = "str", operator = "in", values = ["critical"] }
            })
            next = "page"
          },
          {
            name = "High"
            query = jsonencode({
              models = ["Alert"]
              type   = "object_set"
              with   = { key = "RiskLevel", type = "str", operator = "in", values = ["high"] }
            })
            next = "ticket"
          },
        ]
        default = "end"
      }
    },
    {
      id   = "page"
      next = "end"
      integration_action = {
        slack_template = { external_config_id = var.slack_config_id }
      }
    },
    {
      id   = "ticket"
      next = "in_progress"
      integration_action = {
        jira_cloud_template = { external_config_id = var.jira_config_id }
      }
    },
    {
      id   = "in_progress"
      next = "end"
      change_state_action = {
        change_status_details = { status = "in_progress", reason = "Ticket opened" }
      }
    },
    {
      id  = "end"
      end = {}
    },
  ]
}
