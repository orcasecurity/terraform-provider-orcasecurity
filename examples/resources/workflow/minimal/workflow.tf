variable "slack_config_id" {
  type        = string
  description = "ID of the Slack external service config."
}

resource "orcasecurity_workflow" "slack_new_alerts" {
  name        = "Notify Slack about open alerts"
  description = "Send every open alert to Slack"

  trigger = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type   = "object_set"
      with = {
        type     = "operation"
        operator = "and"
        values = [
          { key = "Status", type = "str", operator = "in", values = ["open", "in_progress"] },
        ]
      }
    })
  }

  start = "notify"
  steps = [
    {
      id   = "notify"
      name = "Send to Slack"
      next = "end"
      integration_action = {
        slack_template = { external_config_id = var.slack_config_id }
      }
    },
    {
      id  = "end"
      end = {}
    },
  ]
}
