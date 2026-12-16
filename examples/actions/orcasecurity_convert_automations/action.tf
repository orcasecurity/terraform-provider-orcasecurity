variable "automation_ids" {
  type        = list(string)
  description = "IDs of the automations to convert into workflows."
}

action "orcasecurity_convert_automations" "convert" {
  config {
    automation_ids = var.automation_ids
  }
}
