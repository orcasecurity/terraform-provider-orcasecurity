---
page_title: "orcasecurity_workflow Resource - orcasecurity"
subcategory: ""
description: |-
  Provides a workflow, which replaces automations. A workflow runs a graph of steps on every alert matching its trigger query.
---

# orcasecurity_workflow (Resource)

Provides a workflow, which replaces automations. A workflow runs a graph of steps on every alert matching its trigger query.

Workflows replace automations, which are deprecated in Orca on 2027-03-31. To move existing automations, follow the [migration guide](../guides/migrate_automation_to_workflow). In FedRAMP environments workflows are not available yet: keep using automations, which stay supported there. Before migrating, confirm with Orca support that workflows are available in your environment.

## Example Usage

A workflow with a single step:

```terraform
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
```

A workflow that branches on a condition, then notifies, waits, or snoozes:

```terraform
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
```

A workflow that routes alerts with a `switch` step, opens a ticket and changes the alert status:

```terraform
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
```

A workflow that lets an AI model choose a branch (`llm_condition`, which needs AI features enabled for the organization) and asks for an AI-generated fix pull request (`ai_fix_pr_action`):

```terraform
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
```

A workflow that runs an AI agent:

```terraform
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
```

A workflow that runs an automatic remediation, either one action for every alert (`remediation_action`) or one action per alert type (`remediation_actions`):

```terraform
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
```

## How steps fit together

`start` names the first step. Every step sets exactly one step type (`integration_action`, `change_state_action`, `ai_fix_pr_action`, `condition`, `switch`, `llm_condition`, `wait` or `end`) and, except for the branching steps (`condition`, `switch`, `llm_condition`) and `end`, a `next` step. A `switch` step lists ordered cases and runs the first one whose query matches; an `llm_condition` step lets an AI model pick one option. Both name the step to run for every outcome, including `default`. A workflow has exactly one `end` step, every step must be reachable from `start`, and the graph must not contain a cycle. Terraform checks this at plan time.

Only the step types and integrations offered by the Orca workflow builder are available. A workflow that uses other step types cannot be read by this provider and has to be managed in the Orca UI.

## Versions

Every change to `start`, `steps` or `siem_token` creates a new workflow `version`. Terraform owns the whole definition: when it sends one, it contains only the step settings this resource models, the same ones the Orca workflow builder sets. Step settings that only the API accepts are not kept. Terraform sends the definition only when one of these changed, so changing the name, description, status, priority or trigger leaves `version` as it was. When `siem_token` is only known after apply, `version` is planned as known after apply.

## Status, business units and priority

`status` is adopted from Orca when it is not set in the configuration, so changes made in the Orca UI do not show up as differences. The business units of a workflow cannot be changed in place: changing `business_units` (including setting it to `[]` to make the workflow global) replaces the workflow. Omit `business_units` to keep the current ones.

`priority` is managed only when it is set. Priorities form one ordering across all workflows in the organization, and the server renumbers other workflows whenever one moves. Space out the values you set and reorder one workflow per apply, or use `-parallelism=1`. Setting `priority` requires a token with the global Rules Create permission.

<!-- schema generated by tfplugindocs -->
## Schema

### Required

- `name` (String) Workflow name, unique within the organization.
- `start` (String) ID of the first step.
- `steps` (Attributes List) The steps of the workflow. Each step sets exactly one step type. (see [below for nested schema](#nestedatt--steps))
- `trigger` (Attributes) What starts the workflow. (see [below for nested schema](#nestedatt--trigger))

### Optional

- `apply_on_existing` (Boolean) When true, the write that carries it also applies the workflow to existing alerts matching the trigger. Sent with the create or update request only; it is not stored or read back.
- `business_units` (Set of String) IDs of the business units the workflow applies to. An empty set makes the workflow global. The business units of a workflow cannot be changed in place: changing this value replaces the workflow. Omit it to keep the current ones.
- `description` (String) Workflow description. Changes made in the Orca UI are adopted when omitted; set to an empty string to clear it.
- `end_time` (String) End time for the workflow as an RFC 3339 timestamp, for example `2030-01-31T23:59:59Z`. The workflow stops triggering new runs after this time. Changes made in the Orca UI are adopted when omitted; set to an empty string to clear it.
- `priority` (Number) Evaluation-order priority (1 = evaluated first). Priorities form a single global ordering across all workflows in the organization; the server renumbers other workflows whenever one moves. Omit to leave ordering unmanaged by Terraform. Setting it requires a token with the global Rules Create (admin) permission. A value above the organization's current highest priority is clamped by the server: on create Terraform warns, on update the apply fails and reports the actual placement.
- `siem_token` (String) ID of the Orca API token a SIEM uses to pull the alerts matching the trigger query (the API token step of the workflow builder in the Orca UI). A token can serve one workflow. Changes made in the Orca UI are adopted when omitted; set to an empty string to detach it.
- `status` (String) Workflow status. Valid values: 'enabled', 'disabled'. Enabling requires business units unless the workflow is global. Changes made in the Orca UI are adopted when omitted.

### Read-Only

- `id` (String) Workflow ID.
- `organization_id` (String) ID of the organization that owns the workflow.
- `version` (Number) Version of the workflow definition. Every change to `start`, `steps` or `siem_token` creates a new version; other changes keep it.

<a id="nestedatt--steps"></a>
### Nested Schema for `steps`

Required:

- `id` (String) Step ID, unique within the workflow. `start` and every `next` refer to it.

Optional:

- `ai_fix_pr_action` (Attributes) Asks for an AI-generated fix for the alert and opens a pull request with it. Set to `{}`; it has no settings. (see [below for nested schema](#nestedatt--steps--ai_fix_pr_action))
- `change_state_action` (Attributes) Changes the state of the alert. Set exactly one of the attributes. (see [below for nested schema](#nestedatt--steps--change_state_action))
- `condition` (Attributes) Branches the workflow: runs `case.next` when the alert matches `case.query`, otherwise `default`. The step must not set `next`. (see [below for nested schema](#nestedatt--steps--condition))
- `end` (Attributes) Terminates the workflow. Set to `{}`. A workflow has exactly one end step and every branch must lead to it. The step must not set `next`. (see [below for nested schema](#nestedatt--steps--end))
- `integration_action` (Attributes) Runs an integration. Set exactly one integration template. (see [below for nested schema](#nestedatt--steps--integration_action))
- `llm_condition` (Attributes) Branches the workflow on the answer of an AI model: the model picks one option for the prompt and the alert, and the workflow runs that option's `next` step. `default` runs when it picks none or fails. Needs AI features to be enabled for the organization. The step must not set `next`. (see [below for nested schema](#nestedatt--steps--llm_condition))
- `name` (String) Display label of the step (at most 100 characters).
- `next` (String) ID of the step that runs after this one. Required on integration, change-state, AI fix and wait steps; not allowed on `condition`, `switch`, `llm_condition` and `end` steps.
- `switch` (Attributes) Branches the workflow on ordered cases: runs the `next` step of the first case whose `query` matches the alert, otherwise `default`. The step must not set `next`. (see [below for nested schema](#nestedatt--steps--switch))
- `wait` (Attributes) Pauses the workflow. (see [below for nested schema](#nestedatt--steps--wait))

<a id="nestedatt--steps--ai_fix_pr_action"></a>
### Nested Schema for `steps.ai_fix_pr_action`


<a id="nestedatt--steps--change_state_action"></a>
### Nested Schema for `steps.change_state_action`

Optional:

- `alert_dismissal_details` (Attributes) Dismiss the alert. (see [below for nested schema](#nestedatt--steps--change_state_action--alert_dismissal_details))
- `alert_score_decrease_details` (Attributes) Decrease the score of the alert. (see [below for nested schema](#nestedatt--steps--change_state_action--alert_score_decrease_details))
- `alert_score_increase_details` (Attributes) Increase the score of the alert. (see [below for nested schema](#nestedatt--steps--change_state_action--alert_score_increase_details))
- `alert_score_specify_details` (Attributes) Details regarding specifying a new score for the selected alerts. (see [below for nested schema](#nestedatt--steps--change_state_action--alert_score_specify_details))
- `change_status_details` (Attributes) Change the status of the alert. (see [below for nested schema](#nestedatt--steps--change_state_action--change_status_details))
- `snooze_template` (Attributes) Snooze alert settings. (see [below for nested schema](#nestedatt--steps--change_state_action--snooze_template))
- `verify_details` (Attributes) Verify the alert. Set to `{}`; it has no settings. (see [below for nested schema](#nestedatt--steps--change_state_action--verify_details))

<a id="nestedatt--steps--change_state_action--alert_dismissal_details"></a>
### Nested Schema for `steps.change_state_action.alert_dismissal_details`

Optional:

- `justification` (String) More detailed reasoning as to why these alerts are being dismissed. Optional; empty string is treated as omitted.
- `reason` (String) The reason these alerts are being dismissed. Optional; empty string is treated as omitted.


<a id="nestedatt--steps--change_state_action--alert_score_decrease_details"></a>
### Nested Schema for `steps.change_state_action.alert_score_decrease_details`

Optional:

- `justification` (String) More detailed reasoning as to why these alerts are having their score changed. Optional; empty string is treated as omitted.
- `reason` (String) The reason these alerts are having their score decreased. Optional; empty string is treated as omitted.


<a id="nestedatt--steps--change_state_action--alert_score_increase_details"></a>
### Nested Schema for `steps.change_state_action.alert_score_increase_details`

Optional:

- `justification` (String) More detailed reasoning as to why these alerts are having their score changed. Optional; empty string is treated as omitted.
- `reason` (String) The reason these alerts are having their score increased. Optional; empty string is treated as omitted.


<a id="nestedatt--steps--change_state_action--alert_score_specify_details"></a>
### Nested Schema for `steps.change_state_action.alert_score_specify_details`

Required:

- `new_score` (Number) New score to be assigned to the selected alerts.

Optional:

- `justification` (String) More detailed reasoning as to why these alerts are having their score changed. Optional; empty string is treated as omitted.
- `reason` (String) The reason these alerts are having their score changed. Optional; empty string is treated as omitted.


<a id="nestedatt--steps--change_state_action--change_status_details"></a>
### Nested Schema for `steps.change_state_action.change_status_details`

Required:

- `status` (String) New status: 'open' or 'in_progress'.

Optional:

- `justification` (String) More detailed reasoning for the status change. Optional; empty string is treated as omitted.
- `reason` (String) The reason the status is changed. Optional; empty string is treated as omitted.


<a id="nestedatt--steps--change_state_action--snooze_template"></a>
### Nested Schema for `steps.change_state_action.snooze_template`

Required:

- `days` (Number) Number of days to snooze (1-365).

Optional:

- `justification` (String) Justification for snoozing. Optional; empty string is treated as omitted.
- `reason` (String) Reason for snoozing. Optional; empty string is treated as omitted.


<a id="nestedatt--steps--change_state_action--verify_details"></a>
### Nested Schema for `steps.change_state_action.verify_details`



<a id="nestedatt--steps--condition"></a>
### Nested Schema for `steps.condition`

Required:

- `case` (Attributes) The single condition case. (see [below for nested schema](#nestedatt--steps--condition--case))
- `default` (String) ID of the step that runs when the query does not match.

<a id="nestedatt--steps--condition--case"></a>
### Nested Schema for `steps.condition.case`

Required:

- `next` (String) ID of the step that runs when the query matches.
- `query` (String) Sonar query as a JSON string, evaluated against the alert.



<a id="nestedatt--steps--end"></a>
### Nested Schema for `steps.end`


<a id="nestedatt--steps--integration_action"></a>
### Nested Schema for `steps.integration_action`

Optional:

- `ai_agent_template` (Attributes) Run an AI agent on the alert. Set exactly one of `custom_agent_id` or `core_agent_id`. (see [below for nested schema](#nestedatt--steps--integration_action--ai_agent_template))
- `aws_security_hub_template` (Attributes) AWS Security Hub template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--aws_security_hub_template))
- `aws_security_lake_template` (Attributes) AWS Security Lake template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--aws_security_lake_template))
- `aws_sns_template` (Attributes) AWS SNS template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--aws_sns_template))
- `aws_sqs_template` (Attributes) AWS SQS template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--aws_sqs_template))
- `azure_devops_template` (Attributes) Azure DevOps template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--azure_devops_template))
- `azure_sentinel_template` (Attributes) Azure Sentinel template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--azure_sentinel_template))
- `chronicle_template` (Attributes) Google Chronicle template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--chronicle_template))
- `coralogix_template` (Attributes) Coralogix template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--coralogix_template))
- `cribl_template` (Attributes) Cribl template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--cribl_template))
- `datadog_template` (Attributes) Datadog template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--datadog_template))
- `email_template` (Attributes) Email settings. Provide `email` recipients, `asset_tag_keys` or `custom_tag_keys` recipients, an email template via `external_config_id`, or any combination. (see [below for nested schema](#nestedatt--steps--integration_action--email_template))
- `gcp_pub_sub_template` (Attributes) GCP Pub/Sub template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--gcp_pub_sub_template))
- `jira_cloud_template` (Attributes) Jira Cloud template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--jira_cloud_template))
- `jira_server_template` (Attributes) Jira Server template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--jira_server_template))
- `lambda_template` (Attributes) AWS Lambda template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--lambda_template))
- `linear_template` (Attributes) Linear template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--linear_template))
- `monday_template` (Attributes) Monday.com template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--monday_template))
- `ms_teams_template` (Attributes) Microsoft Teams template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--ms_teams_template))
- `opsgenie_template` (Attributes) Opsgenie template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--opsgenie_template))
- `pager_duty_template` (Attributes) PagerDuty template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--pager_duty_template))
- `panther_template` (Attributes) Panther template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--panther_template))
- `remediation_template` (Attributes) Remediation (Auto Remediate) settings. Set either `remediation_action` (one action for every alert) or `remediation_actions` (one action per alert type). (see [below for nested schema](#nestedatt--steps--integration_action--remediation_template))
- `servicenow_incidents_template` (Attributes) ServiceNow Incidents template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--servicenow_incidents_template))
- `servicenow_si_incidents_template` (Attributes) ServiceNow Security Incidents template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--servicenow_si_incidents_template))
- `slack_template` (Attributes) Slack template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--slack_template))
- `snowflake_template` (Attributes) Snowflake template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--snowflake_template))
- `splunk_template` (Attributes) Splunk template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--splunk_template))
- `sumo_logic_template` (Attributes) Sumo Logic template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--sumo_logic_template))
- `tines_template` (Attributes) Tines template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--tines_template))
- `torq_template` (Attributes) Torq template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--torq_template))
- `webhook_template` (Attributes) Webhook template to use for the workflow step. (see [below for nested schema](#nestedatt--steps--integration_action--webhook_template))

<a id="nestedatt--steps--integration_action--ai_agent_template"></a>
### Nested Schema for `steps.integration_action.ai_agent_template`

Optional:

- `core_agent_id` (String) ID of a core agent.
- `custom_agent_id` (String) UUID of a custom agent.


<a id="nestedatt--steps--integration_action--aws_security_hub_template"></a>
### Nested Schema for `steps.integration_action.aws_security_hub_template`

Required:

- `external_config_id` (String) AWS Security Hub external service config UUID.


<a id="nestedatt--steps--integration_action--aws_security_lake_template"></a>
### Nested Schema for `steps.integration_action.aws_security_lake_template`

Required:

- `external_config_id` (String) AWS Security Lake external service config UUID.


<a id="nestedatt--steps--integration_action--aws_sns_template"></a>
### Nested Schema for `steps.integration_action.aws_sns_template`

Required:

- `external_config_id` (String) AWS SNS external service config UUID.


<a id="nestedatt--steps--integration_action--aws_sqs_template"></a>
### Nested Schema for `steps.integration_action.aws_sqs_template`

Required:

- `external_config_id` (String) AWS SQS external service config UUID.


<a id="nestedatt--steps--integration_action--azure_devops_template"></a>
### Nested Schema for `steps.integration_action.azure_devops_template`

Required:

- `external_config_id` (String) Azure DevOps external service config UUID.


<a id="nestedatt--steps--integration_action--azure_sentinel_template"></a>
### Nested Schema for `steps.integration_action.azure_sentinel_template`

Required:

- `external_config_id` (String) Azure Sentinel external service config UUID.


<a id="nestedatt--steps--integration_action--chronicle_template"></a>
### Nested Schema for `steps.integration_action.chronicle_template`

Optional:

- `external_config_id` (String) Google Chronicle external service config UUID.


<a id="nestedatt--steps--integration_action--coralogix_template"></a>
### Nested Schema for `steps.integration_action.coralogix_template`

Required:

- `external_config_id` (String) Coralogix external service config UUID.


<a id="nestedatt--steps--integration_action--cribl_template"></a>
### Nested Schema for `steps.integration_action.cribl_template`

Required:

- `external_config_id` (String) Cribl external service config UUID.


<a id="nestedatt--steps--integration_action--datadog_template"></a>
### Nested Schema for `steps.integration_action.datadog_template`

Required:

- `type` (String) Type of Datadog integration. Valid values: 'LOGS', 'EVENT'.

Optional:

- `external_config_id` (String) Datadog external service config UUID.


<a id="nestedatt--steps--integration_action--email_template"></a>
### Nested Schema for `steps.integration_action.email_template`

Optional:

- `asset_tag_keys` (List of String) Asset tag keys whose values are used to derive the email recipients.
- `custom_tag_keys` (List of String) Custom tag keys whose values are used to derive the email recipients.
- `email` (List of String) Email addresses to send the alerts to.
- `external_config_id` (String) Email external service config (template) UUID.
- `multi_alerts` (Boolean) `true` means multiple alerts will be aggregated into 1 email. `false` means the email recipients will receive 1 email per alert.


<a id="nestedatt--steps--integration_action--gcp_pub_sub_template"></a>
### Nested Schema for `steps.integration_action.gcp_pub_sub_template`

Required:

- `external_config_id` (String) GCP Pub/Sub external service config UUID.


<a id="nestedatt--steps--integration_action--jira_cloud_template"></a>
### Nested Schema for `steps.integration_action.jira_cloud_template`

Required:

- `external_config_id` (String) Jira Cloud external service config UUID.

Optional:

- `parent_issue` (String) Automatically nest under this parent issue.


<a id="nestedatt--steps--integration_action--jira_server_template"></a>
### Nested Schema for `steps.integration_action.jira_server_template`

Required:

- `external_config_id` (String) Jira Server external service config UUID.

Optional:

- `parent_issue` (String) Automatically nest under this parent issue.


<a id="nestedatt--steps--integration_action--lambda_template"></a>
### Nested Schema for `steps.integration_action.lambda_template`

Required:

- `external_config_id` (String) AWS Lambda external service config UUID.


<a id="nestedatt--steps--integration_action--linear_template"></a>
### Nested Schema for `steps.integration_action.linear_template`

Required:

- `external_config_id` (String) Linear external service config UUID.


<a id="nestedatt--steps--integration_action--monday_template"></a>
### Nested Schema for `steps.integration_action.monday_template`

Required:

- `external_config_id` (String) Monday.com external service config UUID.


<a id="nestedatt--steps--integration_action--ms_teams_template"></a>
### Nested Schema for `steps.integration_action.ms_teams_template`

Required:

- `external_config_id` (String) Microsoft Teams external service config UUID.


<a id="nestedatt--steps--integration_action--opsgenie_template"></a>
### Nested Schema for `steps.integration_action.opsgenie_template`

Required:

- `external_config_id` (String) Opsgenie external service config UUID.


<a id="nestedatt--steps--integration_action--pager_duty_template"></a>
### Nested Schema for `steps.integration_action.pager_duty_template`

Required:

- `external_config_id` (String) PagerDuty external service config UUID.


<a id="nestedatt--steps--integration_action--panther_template"></a>
### Nested Schema for `steps.integration_action.panther_template`

Required:

- `external_config_id` (String) Panther external service config UUID.


<a id="nestedatt--steps--integration_action--remediation_template"></a>
### Nested Schema for `steps.integration_action.remediation_template`

Optional:

- `remediation_action` (String) The remediation action ID to run (e.g. `AWS-S3-004`).
- `remediation_actions` (Attributes List) The remediation action to run for each alert type. (see [below for nested schema](#nestedatt--steps--integration_action--remediation_template--remediation_actions))

<a id="nestedatt--steps--integration_action--remediation_template--remediation_actions"></a>
### Nested Schema for `steps.integration_action.remediation_template.remediation_actions`

Required:

- `action` (String) The remediation action ID to run for this alert type (e.g. `AWS-S3-006`).
- `alert_type` (String) The alert type, as in the `AlertType` of the alert (e.g. `S3 Bucket Should Enforce HTTPS`).



<a id="nestedatt--steps--integration_action--servicenow_incidents_template"></a>
### Nested Schema for `steps.integration_action.servicenow_incidents_template`

Required:

- `external_config_id` (String) ServiceNow Incidents external service config UUID.


<a id="nestedatt--steps--integration_action--servicenow_si_incidents_template"></a>
### Nested Schema for `steps.integration_action.servicenow_si_incidents_template`

Required:

- `external_config_id` (String) ServiceNow Security Incidents external service config UUID.


<a id="nestedatt--steps--integration_action--slack_template"></a>
### Nested Schema for `steps.integration_action.slack_template`

Required:

- `external_config_id` (String) Slack external service config UUID.


<a id="nestedatt--steps--integration_action--snowflake_template"></a>
### Nested Schema for `steps.integration_action.snowflake_template`

Required:

- `external_config_id` (String) Snowflake external service config UUID.


<a id="nestedatt--steps--integration_action--splunk_template"></a>
### Nested Schema for `steps.integration_action.splunk_template`

Required:

- `external_config_id` (String) Splunk external service config UUID.


<a id="nestedatt--steps--integration_action--sumo_logic_template"></a>
### Nested Schema for `steps.integration_action.sumo_logic_template`

Optional:

- `external_config_id` (String) Sumo Logic external service config UUID.


<a id="nestedatt--steps--integration_action--tines_template"></a>
### Nested Schema for `steps.integration_action.tines_template`

Required:

- `external_config_id` (String) Tines external service config UUID.


<a id="nestedatt--steps--integration_action--torq_template"></a>
### Nested Schema for `steps.integration_action.torq_template`

Required:

- `external_config_id` (String) Torq external service config UUID.


<a id="nestedatt--steps--integration_action--webhook_template"></a>
### Nested Schema for `steps.integration_action.webhook_template`

Required:

- `external_config_id` (String) Webhook external service config UUID.



<a id="nestedatt--steps--llm_condition"></a>
### Nested Schema for `steps.llm_condition`

Required:

- `default` (String) ID of the step that runs when the model picks no option or fails.
- `options` (Attributes List) The answers the model can pick, between 1 and 20. Names must be unique (ignoring case) and cannot be "None of the above". (see [below for nested schema](#nestedatt--steps--llm_condition--options))
- `prompt` (String) The question for the model.

<a id="nestedatt--steps--llm_condition--options"></a>
### Nested Schema for `steps.llm_condition.options`

Required:

- `name` (String) Option name.
- `next` (String) ID of the step that runs when the model picks this option.

Optional:

- `description` (String) Tells the model when to pick this option. Empty string is treated as omitted.



<a id="nestedatt--steps--switch"></a>
### Nested Schema for `steps.switch`

Required:

- `cases` (Attributes List) The cases, evaluated in order. At least one. (see [below for nested schema](#nestedatt--steps--switch--cases))
- `default` (String) ID of the step that runs when no case matches.

<a id="nestedatt--steps--switch--cases"></a>
### Nested Schema for `steps.switch.cases`

Required:

- `next` (String) ID of the step that runs when the query matches.
- `query` (String) Sonar query as a JSON string, evaluated against the alert.

Optional:

- `name` (String) Display label of the case.



<a id="nestedatt--steps--wait"></a>
### Nested Schema for `steps.wait`

Required:

- `seconds` (Number) Seconds to wait (0 to 31536000, one year).



<a id="nestedatt--trigger"></a>
### Nested Schema for `trigger`

Required:

- `sonar_query` (String) Sonar query as a JSON string selecting the alerts the workflow runs on.

## Import

Import a workflow by its ID:

```shell
terraform import orcasecurity_workflow.example <workflow id>
```
