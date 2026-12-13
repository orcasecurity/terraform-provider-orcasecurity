variable "slack_config_id" {
  type        = string
  description = "ID of the Slack external service config."
}

resource "orcasecurity_workflow" "triage" {
  name = "Triage open alerts"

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

  start = "check"
  steps = [
    {
      id = "check"
      condition = {
        case = {
          query = jsonencode({
            models = ["Alert"]
            type   = "object_set"
            with   = { key = "Status", type = "str", operator = "in", values = ["open"] }
          })
          next = "notify"
        }
        default = "snooze"
      }
    },
    {
      id   = "notify"
      next = "cool_down"
      integration_action = {
        slack_template = { external_config_id = var.slack_config_id }
      }
    },
    {
      id   = "cool_down"
      next = "end"
      wait = { seconds = 3600 }
    },
    {
      id   = "snooze"
      next = "end"
      change_state_action = {
        snooze_template = { days = 7, reason = "Not triaged yet" }
      }
    },
    {
      id  = "end"
      end = {}
    },
  ]
}
