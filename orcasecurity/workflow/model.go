package workflow

import (
	"terraform-provider-orcasecurity/orcasecurity/action_templates"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type workflowModel struct {
	ID              types.String  `tfsdk:"id"`
	Name            types.String  `tfsdk:"name"`
	Description     types.String  `tfsdk:"description"`
	Status          types.String  `tfsdk:"status"`
	BusinessUnits   types.Set     `tfsdk:"business_units"`
	EndTime         types.String  `tfsdk:"end_time"`
	Priority        types.Int64   `tfsdk:"priority"`
	Version         types.Int64   `tfsdk:"version"`
	OrganizationID  types.String  `tfsdk:"organization_id"`
	ApplyOnExisting types.Bool    `tfsdk:"apply_on_existing"`
	Trigger         *triggerModel `tfsdk:"trigger"`
	Start           types.String  `tfsdk:"start"`
	SiemToken       types.String  `tfsdk:"siem_token"`
	Steps           []stepModel   `tfsdk:"steps"`
}

type triggerModel struct {
	SonarQuery jsontypes.Normalized `tfsdk:"sonar_query"`
}

type stepModel struct {
	ID                types.String            `tfsdk:"id"`
	Name              types.String            `tfsdk:"name"`
	Next              types.String            `tfsdk:"next"`
	IntegrationAction *integrationActionModel `tfsdk:"integration_action"`
	ChangeStateAction *changeStateActionModel `tfsdk:"change_state_action"`
	AiFixPrAction     *aiFixPrModel           `tfsdk:"ai_fix_pr_action"`
	Condition         *conditionModel         `tfsdk:"condition"`
	Switch            *switchModel            `tfsdk:"switch"`
	LlmCondition      *llmConditionModel      `tfsdk:"llm_condition"`
	Wait              *waitModel              `tfsdk:"wait"`
	End               *endModel               `tfsdk:"end"`
}

type waitModel struct {
	Seconds types.Int64 `tfsdk:"seconds"`
}

type endModel struct{}

type aiFixPrModel struct{}

type switchModel struct {
	Cases   []switchCaseModel `tfsdk:"cases"`
	Default types.String      `tfsdk:"default"`
}

type switchCaseModel struct {
	Name  types.String         `tfsdk:"name"`
	Query jsontypes.Normalized `tfsdk:"query"`
	Next  types.String         `tfsdk:"next"`
}

type llmConditionModel struct {
	Prompt  types.String     `tfsdk:"prompt"`
	Options []llmOptionModel `tfsdk:"options"`
	Default types.String     `tfsdk:"default"`
}

type llmOptionModel struct {
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Next        types.String `tfsdk:"next"`
}

type conditionModel struct {
	Case    *conditionCaseModel `tfsdk:"case"`
	Default types.String        `tfsdk:"default"`
}

type conditionCaseModel struct {
	Query jsontypes.Normalized `tfsdk:"query"`
	Next  types.String         `tfsdk:"next"`
}

type changeStateActionModel struct {
	Dismissal     *action_templates.ReasonJustification `tfsdk:"alert_dismissal_details"`
	Snooze        *action_templates.Snooze              `tfsdk:"snooze_template"`
	ScoreDecrease *action_templates.ReasonJustification `tfsdk:"alert_score_decrease_details"`
	ScoreIncrease *action_templates.ReasonJustification `tfsdk:"alert_score_increase_details"`
	ScoreSpecify  *action_templates.ScoreSpecify        `tfsdk:"alert_score_specify_details"`
	ChangeStatus  *changeStatusModel                    `tfsdk:"change_status_details"`
	Verify        *verifyModel                          `tfsdk:"verify_details"`
}

type changeStatusModel struct {
	Status        types.String `tfsdk:"status"`
	Reason        types.String `tfsdk:"reason"`
	Justification types.String `tfsdk:"justification"`
}

type verifyModel struct{}

type emailModel struct {
	Email            types.List   `tfsdk:"email"`
	AssetTagKeys     types.List   `tfsdk:"asset_tag_keys"`
	CustomTagKeys    types.List   `tfsdk:"custom_tag_keys"`
	MultiAlerts      types.Bool   `tfsdk:"multi_alerts"`
	ExternalConfigID types.String `tfsdk:"external_config_id"`
}

type remediationModel struct {
	RemediationAction  types.String `tfsdk:"remediation_action"`
	RemediationActions types.List   `tfsdk:"remediation_actions"`
}

type aiAgentModel struct {
	CustomAgentID types.String `tfsdk:"custom_agent_id"`
	CoreAgentID   types.String `tfsdk:"core_agent_id"`
}

type integrationActionModel struct {
	AwsSecurityHubTemplate        *action_templates.ExternalConfig           `tfsdk:"aws_security_hub_template"`
	AwsSecurityLakeTemplate       *action_templates.ExternalConfig           `tfsdk:"aws_security_lake_template"`
	AwsSnsTemplate                *action_templates.ExternalConfig           `tfsdk:"aws_sns_template"`
	AwsSqsTemplate                *action_templates.ExternalConfig           `tfsdk:"aws_sqs_template"`
	AzureDevopsTemplate           *action_templates.ExternalConfig           `tfsdk:"azure_devops_template"`
	AzureSentinelTemplate         *action_templates.ExternalConfig           `tfsdk:"azure_sentinel_template"`
	ChronicleTemplate             *action_templates.ExternalConfig           `tfsdk:"chronicle_template"`
	CoralogixTemplate             *action_templates.ExternalConfig           `tfsdk:"coralogix_template"`
	CriblTemplate                 *action_templates.ExternalConfig           `tfsdk:"cribl_template"`
	GcpPubSubTemplate             *action_templates.ExternalConfig           `tfsdk:"gcp_pub_sub_template"`
	LambdaTemplate                *action_templates.ExternalConfig           `tfsdk:"lambda_template"`
	LinearTemplate                *action_templates.ExternalConfig           `tfsdk:"linear_template"`
	MondayTemplate                *action_templates.ExternalConfig           `tfsdk:"monday_template"`
	MsTeamsTemplate               *action_templates.ExternalConfig           `tfsdk:"ms_teams_template"`
	OpsgenieTemplate              *action_templates.ExternalConfig           `tfsdk:"opsgenie_template"`
	PagerDutyTemplate             *action_templates.ExternalConfig           `tfsdk:"pager_duty_template"`
	PantherTemplate               *action_templates.ExternalConfig           `tfsdk:"panther_template"`
	ServiceNowIncidentsTemplate   *action_templates.ExternalConfig           `tfsdk:"servicenow_incidents_template"`
	ServiceNowSIIncidentsTemplate *action_templates.ExternalConfig           `tfsdk:"servicenow_si_incidents_template"`
	SlackTemplate                 *action_templates.ExternalConfig           `tfsdk:"slack_template"`
	SnowflakeTemplate             *action_templates.ExternalConfig           `tfsdk:"snowflake_template"`
	SplunkTemplate                *action_templates.ExternalConfig           `tfsdk:"splunk_template"`
	SumoLogicTemplate             *action_templates.ExternalConfig           `tfsdk:"sumo_logic_template"`
	TinesTemplate                 *action_templates.ExternalConfig           `tfsdk:"tines_template"`
	TorqTemplate                  *action_templates.ExternalConfig           `tfsdk:"torq_template"`
	WebhookTemplate               *action_templates.ExternalConfig           `tfsdk:"webhook_template"`
	JiraCloudTemplate             *action_templates.ExternalConfigWithParent `tfsdk:"jira_cloud_template"`
	JiraServerTemplate            *action_templates.ExternalConfigWithParent `tfsdk:"jira_server_template"`
	DatadogTemplate               *action_templates.Datadog                  `tfsdk:"datadog_template"`
	EmailTemplate                 *emailModel                                `tfsdk:"email_template"`
	RemediationTemplate           *remediationModel                          `tfsdk:"remediation_template"`
	AiAgentTemplate               *aiAgentModel                              `tfsdk:"ai_agent_template"`
}
