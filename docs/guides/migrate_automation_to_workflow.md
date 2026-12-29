---
page_title: "Migrate automations to workflows"
subcategory: ""
description: |-
  Move orcasecurity_automation_v2 resources to orcasecurity_workflow before automations are deprecated on 2027-03-31. Does not apply to FedRAMP yet.
---

# Migrate automations to workflows

Workflows replace automations in Orca. New automation rules can no longer be created in the Orca UI, and automations are deprecated on 2027-03-31 (except in FedRAMP, see below). `orcasecurity_automation_v2` keeps working until then but is deprecated; use [`orcasecurity_workflow`](../resources/workflow) instead.

~> **FedRAMP: do not migrate yet.** Workflows are not available in FedRAMP environments yet, and automations stay supported there after 2027-03-31. Keep using `orcasecurity_automation_v2`, and do not run `orcasecurity_convert_automations`: converting disables the automation, it cannot be enabled again, and the new workflow never runs. Before migrating, confirm with Orca support that workflows are available in your environment.

A workflow is a graph of steps. An automation's trigger query and each of its actions become the workflow's `trigger` and a chain of steps that ends in an `end` step.

## Migrate an existing automation

Follow the steps in this order. Converting disables the automation in Orca, but the `orcasecurity_automation_v2` resource in your configuration still says `enabled`.

~> **Do not leave the `orcasecurity_automation_v2` block in your configuration after converting.** The next plan would try to enable the converted automation again, and the apply fails with "Can't enable automation that was migrated to a workflow". Remove the block, and add the `removed` block, in the same change that imports the workflow (step 2).

1. Convert the automation with the [`orcasecurity_convert_automations`](../actions/convert_automations) action. It needs Terraform 1.14 or later. Declare the action with the IDs of the automations to convert (for an `orcasecurity_automation_v2` resource, that is its `id`):

```terraform
variable "automation_ids" {
  type        = list(string)
  description = "IDs of the automations to convert into workflows."
}

action "orcasecurity_convert_automations" "convert" {
  config {
    automation_ids = var.automation_ids
  }
}
```

   Then invoke it:

   ```shell
   terraform apply -invoke=action.orcasecurity_convert_automations.convert -var 'automation_ids=["<automation id>"]'
   ```

   For each automation the action reports the ID and name of the new workflow. The automation is disabled, not deleted, and the new workflow carries its trigger, business units and actions. If an automation cannot be converted, the action fails and lists the reason for each one; the others stay converted. Running it again for an automation that was already converted reports "already converted to workflow <id>" and creates nothing, as long as that workflow still exists. If the workflow was deleted, running the action again creates a new workflow, which is disabled because the automation is already disabled; set `status = "enabled"` on it after importing. Alternatively, use the migration option in the Orca UI to convert the automation and note the ID of the new workflow.

   Converted workflows are added at the end of the workflow priority order, after all existing workflows. Automations converted in the same run keep their order relative to each other. If the order matters, set `priority` on the workflows after importing them.

2. In one change to your configuration, delete the `resource "orcasecurity_automation_v2"` block (and the `action` block), add a `removed` block so Terraform forgets the automation but leaves it (disabled) in Orca, and add an `import` block for each new workflow:

```terraform
removed {
  from = orcasecurity_automation_v2.slack_critical

  lifecycle {
    destroy = false
  }
}
```

```terraform
variable "workflow_id" {
  type        = string
  description = "ID of the workflow reported by the convert action or shown in the Orca UI."
}

import {
  to = orcasecurity_workflow.slack_critical
  id = var.workflow_id
}
```

   There must be no `orcasecurity_workflow` resource with the imported name yet, because Terraform writes it for you:

   ```shell
   terraform plan -var workflow_id=<workflow id> -generate-config-out=generated.tf
   ```

3. Review `generated.tf`, move it into your configuration, and apply. The import block can be removed after the apply.

   ```shell
   terraform apply -var workflow_id=<workflow id>
   ```

4. Run `terraform plan`. It reports no changes.

The new workflow keeps the automation's business units. Changing `business_units` on the workflow later replaces it (the Orca API does not allow changing them in place, so the provider recreates the workflow), unlike on the automation.

If you prefer to write the workflow yourself instead of converting it, create it with the configuration below and delete the automation when you are ready to switch over. Two enabled rules that match the same alerts both run.

## How automation settings map to workflow settings

| `orcasecurity_automation_v2` | `orcasecurity_workflow` |
| --- | --- |
| `filter.sonar_query` | `trigger.sonar_query` |
| `name`, `description`, `status`, `end_time`, `priority`, `apply_on_existing` | the same attributes |
| `business_units` (list, changing it replaces the automation) | `business_units` (set, changing it replaces the workflow) |
| each action template, for example `slack_template` | one step with `integration_action = { slack_template = ... }`, same arguments |
| `alert_dismissal_details`, `alert_score_*_details`, `snooze_template` | one step with `change_state_action = { ... }`, same arguments |
| the actions of one automation, in the order they run | steps linked with `next`, ending in an `end` step |

The side-by-side example below shows one automation and the equivalent workflow.

Differences to keep in mind:

- Only the integrations offered by the workflow builder in the Orca UI are available. `opus_template` has no workflow step. `api_token_template` becomes the workflow's top-level `siem_token` attribute. `azure_devops_template` has no `parent_issue`.
- `datadog_template`, `sumo_logic_template` and `chronicle_template` may omit `external_config_id` in a workflow when the organization has a single configuration of that integration.
- `email_template` can set an email template through `external_config_id` instead of, or together with, `email`.
- A workflow can branch with a `condition` step and pause with a `wait` step, which automations cannot.
- A workflow's `version` changes whenever its steps change.
- `orcasecurity_automation_v2_priorities` is replaced by the [`orcasecurity_workflows`](../data-sources/workflows) data source, which lists workflows in evaluation order. `orcasecurity_automation_v2_priority_order` has no replacement; set `priority` on the workflows instead.

### Automation

```terraform
resource "orcasecurity_automation_v2" "critical_alerts" {
  name = "Critical alerts"

  filter = {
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

  slack_template      = { external_config_id = var.slack_config_id }
  jira_cloud_template = { external_config_id = var.jira_config_id, parent_issue = "SEC-1" }
  datadog_template    = { external_config_id = var.datadog_config_id, type = "EVENT" }
  email_template      = { email = ["secops@example.com"], multi_alerts = true }
  snooze_template     = { days = 7, reason = "Reviewed" }
}
```

### Workflow

```terraform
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
```

The variables used by both examples:

```terraform
variable "slack_config_id" {
  type = string
}

variable "jira_config_id" {
  type = string
}

variable "datadog_config_id" {
  type = string
}
```
