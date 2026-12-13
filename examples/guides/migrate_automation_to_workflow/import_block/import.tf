variable "workflow_id" {
  type        = string
  description = "ID of the workflow created by the migration in the Orca UI."
}

import {
  to = orcasecurity_workflow.slack_critical
  id = var.workflow_id
}
