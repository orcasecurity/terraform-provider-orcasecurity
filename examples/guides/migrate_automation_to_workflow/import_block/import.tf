variable "workflow_id" {
  type        = string
  description = "ID of the workflow reported by the convert action or shown in the Orca UI."
}

import {
  to = orcasecurity_workflow.slack_critical
  id = var.workflow_id
}
