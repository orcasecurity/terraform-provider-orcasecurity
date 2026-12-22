resource "orcasecurity_workflow" "remediate_per_alert_type" {
  name = "Auto remediate S3 alerts"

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

  start = "remediate"
  steps = [
    {
      id   = "remediate"
      next = "end"
      integration_action = {
        remediation_template = {
          remediation_actions = [
            { alert_type = "S3 Bucket Object Versioning not Enabled", action = "AWS-S3-003" },
            { alert_type = "S3 Bucket Should Enforce HTTPS", action = "AWS-S3-006" },
          ]
        }
      }
    },
    {
      id  = "end"
      end = {}
    },
  ]
}

resource "orcasecurity_workflow" "remediate_single_action" {
  name = "Block public access on S3 alerts"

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

  start = "remediate"
  steps = [
    {
      id   = "remediate"
      next = "end"
      integration_action = {
        remediation_template = { remediation_action = "AWS-S3-004" }
      }
    },
    {
      id  = "end"
      end = {}
    },
  ]
}
