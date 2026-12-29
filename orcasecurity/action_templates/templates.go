package action_templates

import (
	"fmt"
	"terraform-provider-orcasecurity/orcasecurity/api_client"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type ExternalConfig struct {
	ExternalConfigID types.String `tfsdk:"external_config_id"`
}

type ExternalConfigWithParent struct {
	ExternalConfigID types.String `tfsdk:"external_config_id"`
	ParentIssueID    types.String `tfsdk:"parent_issue"`
}

type Datadog struct {
	ExternalConfigID types.String `tfsdk:"external_config_id"`
	Type             types.String `tfsdk:"type"`
}

type Remediation struct {
	RemediationAction types.String `tfsdk:"remediation_action"`
}

type ReasonJustification struct {
	Reason        types.String `tfsdk:"reason"`
	Justification types.String `tfsdk:"justification"`
}

type ScoreSpecify struct {
	NewScore      types.Float64 `tfsdk:"new_score"`
	Reason        types.String  `tfsdk:"reason"`
	Justification types.String  `tfsdk:"justification"`
}

type Snooze struct {
	Days          types.Int64  `tfsdk:"days"`
	Reason        types.String `tfsdk:"reason"`
	Justification types.String `tfsdk:"justification"`
}

type Spec struct {
	Attr       string
	Label      string
	ActionType int32
}

var ExternalConfigSpecs = []Spec{
	{"aws_security_hub_template", "AWS Security Hub", api_client.AutomationAWSSecurityHubID},
	{"aws_security_lake_template", "AWS Security Lake", api_client.AutomationAwsSecurityLakeID},
	{"aws_sqs_template", "AWS SQS", api_client.AutomationAwsSqsID},
	{"aws_sns_template", "AWS SNS", api_client.AutomationAwsSnsID},
	{"azure_sentinel_template", "Azure Sentinel", api_client.AutomationAzureSentinelID},
	{"chronicle_template", "Google Chronicle", api_client.AutomationChronicleID},
	{"coralogix_template", "Coralogix", api_client.AutomationCoralogixID},
	{"cribl_template", "Cribl", api_client.AutomationCriblID},
	{"gcp_pub_sub_template", "GCP Pub/Sub", api_client.AutomationGcpPubSubID},
	{"linear_template", "Linear", api_client.AutomationLinearID},
	{"monday_template", "Monday.com", api_client.AutomationMondayID},
	{"ms_teams_template", "Microsoft Teams", api_client.AutomationMsTeamsID},
	{"opsgenie_template", "Opsgenie", api_client.AutomationOpsgenieID},
	{"pager_duty_template", "PagerDuty", api_client.AutomationPagerDutyID},
	{"panther_template", "Panther", api_client.AutomationPantherID},
	{"servicenow_incidents_template", "ServiceNow Incidents", api_client.AutomationServiceNowIncidentsID},
	{"servicenow_si_incidents_template", "ServiceNow Security Incidents", api_client.AutomationServiceNowSIIncidentsID},
	{"slack_template", "Slack", api_client.AutomationSlackID},
	{"snowflake_template", "Snowflake", api_client.AutomationSnowflakeID},
	{"splunk_template", "Splunk", api_client.AutomationSplunkID},
	{"sumo_logic_template", "Sumo Logic", api_client.AutomationSumoLogicID},
	{"tines_template", "Tines", api_client.AutomationTinesID},
	{"torq_template", "Torq", api_client.AutomationTorqID},
	{"webhook_template", "Webhook", api_client.AutomationWebhookID},
}

func OptionalString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:    true,
		Description: description,
	}
}

func configIDAttr(label string, required bool) schema.StringAttribute {
	return schema.StringAttribute{
		Required:    required,
		Optional:    !required,
		Description: fmt.Sprintf("%s external service config UUID.", label),
	}
}

func ExternalConfigSchema(label, subject string, configRequired bool) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional:    true,
		Description: fmt.Sprintf("%s template to use for the %s.", label, subject),
		Attributes: map[string]schema.Attribute{
			"external_config_id": configIDAttr(label, configRequired),
		},
	}
}

func ExternalConfigWithParentSchema(label, subject, parentDescription string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional:    true,
		Description: fmt.Sprintf("%s template to use for the %s.", label, subject),
		Attributes: map[string]schema.Attribute{
			"external_config_id": configIDAttr(label, true),
			"parent_issue": schema.StringAttribute{
				Optional:    true,
				Description: parentDescription,
			},
		},
	}
}

func DatadogSchema(subject string, configRequired bool) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional:    true,
		Description: fmt.Sprintf("Datadog template to use for the %s.", subject),
		Attributes: map[string]schema.Attribute{
			"external_config_id": configIDAttr("Datadog", configRequired),
			"type": schema.StringAttribute{
				Required:    true,
				Description: "Type of Datadog integration. Valid values: 'LOGS', 'EVENT'.",
				Validators: []validator.String{
					stringvalidator.OneOf("LOGS", "EVENT"),
				},
			},
		},
	}
}

func RemediationSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional:    true,
		Description: "Remediation (Auto Remediate) settings.",
		Attributes: map[string]schema.Attribute{
			"remediation_action": schema.StringAttribute{
				Required:    true,
				Description: "The remediation action ID to run (e.g. `AWS-S3-004`).",
			},
		},
	}
}

func ReasonJustificationSchema(description, reasonDescription, justificationDescription string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional:    true,
		Description: description,
		Attributes: map[string]schema.Attribute{
			"reason":        OptionalString(reasonDescription),
			"justification": OptionalString(justificationDescription),
		},
	}
}

func ScoreSpecifySchema(justificationDescription string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional:    true,
		Description: "Details regarding specifying a new score for the selected alerts.",
		Attributes: map[string]schema.Attribute{
			"new_score": schema.Float64Attribute{
				Required:    true,
				Description: "New score to be assigned to the selected alerts.",
			},
			"reason":        OptionalString("The reason these alerts are having their score changed. Optional; empty string is treated as omitted."),
			"justification": OptionalString(justificationDescription),
		},
	}
}

func SnoozeSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional:    true,
		Description: "Snooze alert settings.",
		Attributes: map[string]schema.Attribute{
			"days": schema.Int64Attribute{
				Required:    true,
				Description: "Number of days to snooze (1-365).",
				Validators: []validator.Int64{
					int64validator.Between(1, 365),
				},
			},
			"reason":        OptionalString("Reason for snoozing. Optional; empty string is treated as omitted."),
			"justification": OptionalString("Justification for snoozing. Optional; empty string is treated as omitted."),
		},
	}
}

const AutomationDeprecationMessage = "Automations are deprecated in Orca on 2027-03-31 and replaced by workflows. " +
	"Use orcasecurity_workflow instead; see the migration guide at " +
	"https://registry.terraform.io/providers/orcasecurity/orcasecurity/latest/docs/guides/migrate_automation_to_workflow. " +
	"FedRAMP: workflows are not available yet and automations stay supported. " +
	"Keep using automations there and do not run orcasecurity_convert_automations. " +
	"Before migrating, confirm with Orca support that workflows are available in your environment."
