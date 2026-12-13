variable "custom_agent_id" {
  type        = string
  description = "UUID of a custom AI agent that can run on alerts."
}

resource "orcasecurity_workflow" "ai_agent" {
  name = "Run an AI agent on new alerts"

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

  start = "agent"
  steps = [
    {
      id   = "agent"
      next = "end"
      integration_action = {
        ai_agent_template = { custom_agent_id = var.custom_agent_id }
      }
    },
    {
      id  = "end"
      end = {}
    },
  ]
}
