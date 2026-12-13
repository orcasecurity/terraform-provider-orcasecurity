variable "slack_config_id" {
  type        = string
  description = "ID of the Slack external service config."
}

resource "orcasecurity_workflow" "ai_triage" {
  name = "AI triage of open alerts"

  trigger = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type   = "object_set"
      with   = { key = "Status", type = "str", operator = "in", values = ["open"] }
    })
  }

  start = "assess"
  steps = [
    {
      id = "assess"
      llm_condition = {
        prompt = "Can an attacker exploit this alert from the internet?"
        options = [
          { name = "Exploitable", description = "The affected asset is reachable from the internet and the weakness is exploitable.", next = "notify" },
          { name = "Not exploitable", next = "dismiss" },
        ]
        default = "notify"
      }
    },
    {
      id   = "notify"
      next = "fix"
      integration_action = {
        slack_template = { external_config_id = var.slack_config_id }
      }
    },
    {
      id               = "fix"
      next             = "end"
      ai_fix_pr_action = {}
    },
    {
      id   = "dismiss"
      next = "end"
      change_state_action = {
        alert_dismissal_details = { reason = "Not exploitable" }
      }
    },
    {
      id  = "end"
      end = {}
    },
  ]
}
