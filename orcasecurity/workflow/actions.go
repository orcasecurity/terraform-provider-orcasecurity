package workflow

import (
	"context"
	"fmt"
	"terraform-provider-orcasecurity/orcasecurity/action_templates"
	"terraform-provider-orcasecurity/orcasecurity/api_client"
	"terraform-provider-orcasecurity/orcasecurity/tfconv"
	"terraform-provider-orcasecurity/orcasecurity/tfvalidate"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	stepSubject         = "workflow step"
	aiAgentActionTypeID = 42
	actionTypeIntegr    = "integration_action"
	actionTypeChange    = "change_state_action"
)

type integrationCodec interface {
	attr() string
	actionType() int32
	schema() schema.SingleNestedAttribute
	toAPI(m *integrationActionModel) (data map[string]interface{}, externalConfigID *string, ok bool)
	fromAPI(data map[string]interface{}, externalConfigID *string) *integrationActionModel
	keepEmpty(dst, prior *integrationActionModel)
}

type integration[T any] struct {
	name       string
	id         int32
	attrSchema schema.SingleNestedAttribute
	field      func(*integrationActionModel) **T
	encode     func(*T) (map[string]interface{}, *string)
	decode     func(map[string]interface{}, *string) *T
	empty      func(dst, prior *T)
}

func (c integration[T]) attr() string                         { return c.name }
func (c integration[T]) actionType() int32                    { return c.id }
func (c integration[T]) schema() schema.SingleNestedAttribute { return c.attrSchema }

func (c integration[T]) toAPI(m *integrationActionModel) (map[string]interface{}, *string, bool) {
	v := *c.field(m)
	if v == nil {
		return nil, nil, false
	}
	data, ext := c.encode(v)
	return data, ext, true
}

func (c integration[T]) fromAPI(data map[string]interface{}, ext *string) *integrationActionModel {
	m := &integrationActionModel{}
	*c.field(m) = c.decode(data, ext)
	return m
}

func (c integration[T]) keepEmpty(dst, prior *integrationActionModel) {
	d, p := *c.field(dst), *c.field(prior)
	if d != nil && p != nil {
		c.empty(d, p)
	}
}

var optionalConfigAttrs = map[string]bool{"sumo_logic_template": true, "chronicle_template": true}

var externalConfigFields = map[string]func(*integrationActionModel) **action_templates.ExternalConfig{
	"aws_security_hub_template":  func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.AwsSecurityHubTemplate },
	"aws_security_lake_template": func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.AwsSecurityLakeTemplate },
	"aws_sns_template":           func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.AwsSnsTemplate },
	"aws_sqs_template":           func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.AwsSqsTemplate },
	"azure_devops_template":      func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.AzureDevopsTemplate },
	"azure_sentinel_template":    func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.AzureSentinelTemplate },
	"chronicle_template":         func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.ChronicleTemplate },
	"coralogix_template":         func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.CoralogixTemplate },
	"cribl_template":             func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.CriblTemplate },
	"gcp_pub_sub_template":       func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.GcpPubSubTemplate },
	"lambda_template":            func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.LambdaTemplate },
	"linear_template":            func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.LinearTemplate },
	"monday_template":            func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.MondayTemplate },
	"ms_teams_template":          func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.MsTeamsTemplate },
	"opsgenie_template":          func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.OpsgenieTemplate },
	"pager_duty_template":        func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.PagerDutyTemplate },
	"panther_template":           func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.PantherTemplate },
	"servicenow_incidents_template": func(m *integrationActionModel) **action_templates.ExternalConfig {
		return &m.ServiceNowIncidentsTemplate
	},
	"servicenow_si_incidents_template": func(m *integrationActionModel) **action_templates.ExternalConfig {
		return &m.ServiceNowSIIncidentsTemplate
	},
	"slack_template":      func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.SlackTemplate },
	"snowflake_template":  func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.SnowflakeTemplate },
	"splunk_template":     func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.SplunkTemplate },
	"sumo_logic_template": func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.SumoLogicTemplate },
	"tines_template":      func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.TinesTemplate },
	"torq_template":       func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.TorqTemplate },
	"webhook_template":    func(m *integrationActionModel) **action_templates.ExternalConfig { return &m.WebhookTemplate },
}

var integrationCodecs = buildIntegrationCodecs()

func stringPtr(s types.String) *string {
	if !tfconv.StringIsSet(s) {
		return nil
	}
	v := s.ValueString()
	return &v
}

func dataString(data map[string]interface{}, key string) types.String {
	s, _ := data[key].(string)
	return tfconv.StringOrNull(s)
}

func setOptional(data map[string]interface{}, key string, value types.String) {
	if tfconv.StringIsSet(value) {
		data[key] = value.ValueString()
	}
}

func externalConfigCodec(attr, label string, actionType int32) integration[action_templates.ExternalConfig] {
	return integration[action_templates.ExternalConfig]{
		name:       attr,
		id:         actionType,
		attrSchema: action_templates.ExternalConfigSchema(label, stepSubject, !optionalConfigAttrs[attr]),
		field:      externalConfigFields[attr],
		encode: func(m *action_templates.ExternalConfig) (map[string]interface{}, *string) {
			return map[string]interface{}{}, stringPtr(m.ExternalConfigID)
		},
		decode: func(_ map[string]interface{}, ext *string) *action_templates.ExternalConfig {
			return &action_templates.ExternalConfig{ExternalConfigID: tfconv.StringPtrOrNull(ext)}
		},
		empty: func(dst, prior *action_templates.ExternalConfig) {
			keepEmpty(&dst.ExternalConfigID, prior.ExternalConfigID)
		},
	}
}

func parentCodec(attr, label string, actionType int32, field func(*integrationActionModel) **action_templates.ExternalConfigWithParent) integrationCodec {
	return integration[action_templates.ExternalConfigWithParent]{
		name:       attr,
		id:         actionType,
		attrSchema: action_templates.ExternalConfigWithParentSchema(label, stepSubject, "Automatically nest under this parent issue."),
		field:      field,
		encode: func(m *action_templates.ExternalConfigWithParent) (map[string]interface{}, *string) {
			data := map[string]interface{}{}
			setOptional(data, "parent_id", m.ParentIssueID)
			return data, stringPtr(m.ExternalConfigID)
		},
		decode: func(data map[string]interface{}, ext *string) *action_templates.ExternalConfigWithParent {
			return &action_templates.ExternalConfigWithParent{ExternalConfigID: tfconv.StringPtrOrNull(ext), ParentIssueID: dataString(data, "parent_id")}
		},
		empty: func(dst, prior *action_templates.ExternalConfigWithParent) {
			keepEmpty(&dst.ExternalConfigID, prior.ExternalConfigID)
			keepEmpty(&dst.ParentIssueID, prior.ParentIssueID)
		},
	}
}

func datadogCodec() integrationCodec {
	return integration[action_templates.Datadog]{
		name:       "datadog_template",
		id:         api_client.AutomationDatadogID,
		attrSchema: action_templates.DatadogSchema(stepSubject, false),
		field:      func(m *integrationActionModel) **action_templates.Datadog { return &m.DatadogTemplate },
		encode: func(m *action_templates.Datadog) (map[string]interface{}, *string) {
			return map[string]interface{}{"type": m.Type.ValueString()}, stringPtr(m.ExternalConfigID)
		},
		decode: func(data map[string]interface{}, ext *string) *action_templates.Datadog {
			return &action_templates.Datadog{ExternalConfigID: tfconv.StringPtrOrNull(ext), Type: dataString(data, "type")}
		},
		empty: func(dst, prior *action_templates.Datadog) {
			keepEmpty(&dst.ExternalConfigID, prior.ExternalConfigID)
			keepEmpty(&dst.Type, prior.Type)
		},
	}
}

func remediationCodec() integration[remediationModel] {
	return integration[remediationModel]{
		name:  "remediation_template",
		id:    api_client.AutomationRemediationID,
		field: func(m *integrationActionModel) **remediationModel { return &m.RemediationTemplate },
		attrSchema: schema.SingleNestedAttribute{
			Optional:    true,
			Description: "Remediation (Auto Remediate) settings. Set either `remediation_action` (one action for every alert) or `remediation_actions` (one action per alert type).",
			Validators:  []validator.Object{tfvalidate.ExactlyOneChildSet("remediation_action", "remediation_actions")},
			Attributes: map[string]schema.Attribute{
				"remediation_action": schema.StringAttribute{
					Optional:    true,
					Description: "The remediation action ID to run (e.g. `AWS-S3-004`).",
				},
				"remediation_actions": schema.ListNestedAttribute{
					Optional:    true,
					Description: "The remediation action to run for each alert type.",
					Validators:  []validator.List{listvalidator.SizeAtLeast(1)},
					NestedObject: schema.NestedAttributeObject{
						Attributes: map[string]schema.Attribute{
							"alert_type": schema.StringAttribute{Required: true, Description: "The alert type, as in the `AlertType` of the alert (e.g. `S3 Bucket Should Enforce HTTPS`)."},
							"action":     schema.StringAttribute{Required: true, Description: "The remediation action ID to run for this alert type (e.g. `AWS-S3-006`)."},
						},
					},
				},
			},
		},
		encode: func(m *remediationModel) (map[string]interface{}, *string) {
			if tfconv.Known(m.RemediationActions) && !m.RemediationActions.IsNull() {
				pairs := []interface{}{}
				for _, e := range m.RemediationActions.Elements() {
					attrs := e.(types.Object).Attributes()
					pairs = append(pairs, map[string]interface{}{
						"alert_type": attrs["alert_type"].(types.String).ValueString(),
						"action":     attrs["action"].(types.String).ValueString(),
					})
				}
				return map[string]interface{}{"remediation_actions": pairs}, nil
			}
			return map[string]interface{}{"remediation_action": m.RemediationAction.ValueString()}, nil
		},
		decode: func(data map[string]interface{}, _ *string) *remediationModel {
			m := &remediationModel{RemediationAction: dataString(data, "remediation_action"), RemediationActions: types.ListNull(remediationPairType)}
			if raw, ok := data["remediation_actions"].([]interface{}); ok && len(raw) > 0 {
				pairs := make([]attr.Value, 0, len(raw))
				for _, e := range raw {
					p, _ := e.(map[string]interface{})
					pairs = append(pairs, types.ObjectValueMust(remediationPairType.AttrTypes, map[string]attr.Value{
						"alert_type": dataString(p, "alert_type"),
						"action":     dataString(p, "action"),
					}))
				}
				m.RemediationActions = types.ListValueMust(remediationPairType, pairs)
				m.RemediationAction = types.StringNull()
			}
			return m
		},
		empty: func(dst, prior *remediationModel) {
			keepEmpty(&dst.RemediationAction, prior.RemediationAction)
		},
	}
}

var remediationPairType = types.ObjectType{AttrTypes: map[string]attr.Type{"alert_type": types.StringType, "action": types.StringType}}

func emailCodec() integrationCodec {
	return integration[emailModel]{
		name:  "email_template",
		id:    api_client.AutomationEmailID,
		field: func(m *integrationActionModel) **emailModel { return &m.EmailTemplate },
		attrSchema: schema.SingleNestedAttribute{
			Optional:    true,
			Description: "Email settings. Provide `email` recipients, `asset_tag_keys` or `custom_tag_keys` recipients, an email template via `external_config_id`, or any combination.",
			Validators:  []validator.Object{emailTarget{}},
			Attributes: map[string]schema.Attribute{
				"email": schema.ListAttribute{
					ElementType: types.StringType,
					Optional:    true,
					Description: "Email addresses to send the alerts to.",
					Validators:  []validator.List{listvalidator.SizeAtLeast(1)},
				},
				"asset_tag_keys": schema.ListAttribute{
					ElementType: types.StringType,
					Optional:    true,
					Description: "Asset tag keys whose values are used to derive the email recipients.",
					Validators:  []validator.List{listvalidator.SizeAtLeast(1)},
				},
				"custom_tag_keys": schema.ListAttribute{
					ElementType: types.StringType,
					Optional:    true,
					Description: "Custom tag keys whose values are used to derive the email recipients.",
					Validators:  []validator.List{listvalidator.SizeAtLeast(1)},
				},
				"multi_alerts": schema.BoolAttribute{
					Optional:    true,
					Description: "`true` means multiple alerts will be aggregated into 1 email. `false` means the email recipients will receive 1 email per alert.",
				},
				"external_config_id": schema.StringAttribute{
					Optional:    true,
					Description: "Email external service config (template) UUID.",
				},
			},
		},
		encode: encodeEmail,
		decode: decodeEmail,
		empty: func(dst, prior *emailModel) {
			keepEmpty(&dst.ExternalConfigID, prior.ExternalConfigID)
		},
	}
}

type emailTarget struct{}

func (emailTarget) Description(context.Context) string {
	return "at least one recipient in `email`, `asset_tag_keys` or `custom_tag_keys`, or an `external_config_id`, must be set"
}

func (v emailTarget) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (emailTarget) ValidateObject(_ context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	ext := stringAttr(req.ConfigValue, "external_config_id")
	if ext.IsUnknown() || tfconv.StringIsSet(ext) {
		return
	}
	for _, name := range []string{"email", "asset_tag_keys", "custom_tag_keys"} {
		list, _ := req.ConfigValue.Attributes()[name].(types.List)
		if list.IsUnknown() || len(list.Elements()) > 0 {
			return
		}
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Missing email target", "Set at least one address in `email`, tag keys in `asset_tag_keys` or `custom_tag_keys`, or an email template through `external_config_id`. An empty list is not enough.")
}

func encodeEmail(m *emailModel) (map[string]interface{}, *string) {
	data := map[string]interface{}{}
	for key, tags := range map[string]types.List{"email": m.Email, "asset_tag_keys": m.AssetTagKeys, "custom_tag_keys": m.CustomTagKeys} {
		if tfconv.Known(tags) && len(tags.Elements()) > 0 {
			data[key] = tfconv.ListToStringSliceNonNull(tags)
		}
	}
	if tfconv.Known(m.MultiAlerts) {
		data["multi_alerts"] = m.MultiAlerts.ValueBool()
	}
	return data, stringPtr(m.ExternalConfigID)
}

func decodeEmail(data map[string]interface{}, ext *string) *emailModel {
	m := &emailModel{ExternalConfigID: tfconv.StringPtrOrNull(ext), Email: nonEmptyList(data["email"]), AssetTagKeys: nonEmptyList(data["asset_tag_keys"]), CustomTagKeys: nonEmptyList(data["custom_tag_keys"]), MultiAlerts: types.BoolNull()}
	if b, ok := data["multi_alerts"].(bool); ok {
		m.MultiAlerts = types.BoolValue(b)
	}
	return m
}

func nonEmptyList(raw any) types.List {
	values := stringsFrom(raw)
	if len(values) == 0 {
		return types.ListNull(types.StringType)
	}
	return types.ListValueMust(types.StringType, stringValuesOf(values))
}

func stringValuesOf(values []string) []attr.Value {
	out := make([]attr.Value, len(values))
	for i, v := range values {
		out[i] = types.StringValue(v)
	}
	return out
}

func stringsFrom(v any) []string {
	raw, _ := v.([]interface{})
	out := make([]string, 0, len(raw))
	for _, e := range raw {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func aiAgentCodec() integrationCodec {
	return integration[aiAgentModel]{
		name:  "ai_agent_template",
		id:    aiAgentActionTypeID,
		field: func(m *integrationActionModel) **aiAgentModel { return &m.AiAgentTemplate },
		attrSchema: schema.SingleNestedAttribute{
			Optional:    true,
			Description: "Run an AI agent on the alert. Set exactly one of `custom_agent_id` or `core_agent_id`.",
			Validators:  []validator.Object{tfvalidate.ExactlyOneChildSet("custom_agent_id", "core_agent_id")},
			Attributes: map[string]schema.Attribute{
				"custom_agent_id": schema.StringAttribute{Optional: true, Description: "UUID of a custom agent."},
				"core_agent_id":   schema.StringAttribute{Optional: true, Description: "ID of a core agent."},
			},
		},
		encode: func(m *aiAgentModel) (map[string]interface{}, *string) {
			data := map[string]interface{}{}
			setOptional(data, "custom_agent_id", m.CustomAgentID)
			setOptional(data, "core_agent_id", m.CoreAgentID)
			return data, nil
		},
		decode: func(data map[string]interface{}, _ *string) *aiAgentModel {
			return &aiAgentModel{CustomAgentID: dataString(data, "custom_agent_id"), CoreAgentID: dataString(data, "core_agent_id")}
		},
		empty: func(dst, prior *aiAgentModel) {
			keepEmpty(&dst.CustomAgentID, prior.CustomAgentID)
			keepEmpty(&dst.CoreAgentID, prior.CoreAgentID)
		},
	}
}

var serviceNowTypes = map[string]string{"servicenow_incidents_template": "ITSM", "servicenow_si_incidents_template": "SIR"}

func withIncidentType(c integration[action_templates.ExternalConfig], incidentType string) integration[action_templates.ExternalConfig] {
	inner := c.encode
	c.encode = func(m *action_templates.ExternalConfig) (map[string]interface{}, *string) {
		data, ext := inner(m)
		data["type"] = incidentType
		return data, ext
	}
	return c
}

func buildIntegrationCodecs() []integrationCodec {
	var codecs []integrationCodec
	for _, s := range action_templates.ExternalConfigSpecs {
		c := externalConfigCodec(s.Attr, s.Label, s.ActionType)
		if incidentType, ok := serviceNowTypes[s.Attr]; ok {
			c = withIncidentType(c, incidentType)
		}
		codecs = append(codecs, c)
	}
	return append(codecs,
		externalConfigCodec("lambda_template", "AWS Lambda", api_client.AutomationAwsLambdaID),
		externalConfigCodec("azure_devops_template", "Azure DevOps", api_client.AutomationAzureDevopsID),
		parentCodec("jira_cloud_template", "Jira Cloud", api_client.AutomationJiraID,
			func(m *integrationActionModel) **action_templates.ExternalConfigWithParent {
				return &m.JiraCloudTemplate
			}),
		parentCodec("jira_server_template", "Jira Server", api_client.AutomationJiraServerID,
			func(m *integrationActionModel) **action_templates.ExternalConfigWithParent {
				return &m.JiraServerTemplate
			}),
		datadogCodec(),
		remediationCodec(),
		emailCodec(),
		aiAgentCodec(),
	)
}

func integrationSchema() schema.SingleNestedAttribute {
	attrs := make(map[string]schema.Attribute, len(integrationCodecs))
	names := make([]string, 0, len(integrationCodecs))
	for _, c := range integrationCodecs {
		attrs[c.attr()] = c.schema()
		names = append(names, c.attr())
	}
	return schema.SingleNestedAttribute{
		Optional:    true,
		Description: "Runs an integration. Set exactly one integration template.",
		Validators:  []validator.Object{tfvalidate.ExactlyOneChildSet(names...)},
		Attributes:  attrs,
	}
}

func integrationToAPI(m *integrationActionModel) (api_client.WorkflowAction, bool) {
	for _, c := range integrationCodecs {
		data, ext, ok := c.toAPI(m)
		if !ok {
			continue
		}
		return api_client.WorkflowAction{
			Type:       actionTypeIntegr,
			ActionType: c.actionType(),
			Params:     map[string]interface{}{"data": data, "external_config_id": ext},
		}, true
	}
	return api_client.WorkflowAction{}, false
}

func integrationFromAPI(a api_client.WorkflowAction) (*integrationActionModel, error) {
	for _, c := range integrationCodecs {
		if c.actionType() != a.ActionType {
			continue
		}
		data, _ := a.Params["data"].(map[string]interface{})
		var ext *string
		if s, ok := a.Params["external_config_id"].(string); ok && s != "" {
			ext = &s
		}
		return c.fromAPI(data, ext), nil
	}
	return nil, fmt.Errorf("integration action type %d is not supported by this provider; manage this workflow in the Orca UI", a.ActionType)
}

func changeStateSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional:    true,
		Description: "Changes the state of the alert. Set exactly one of the attributes.",
		Validators: []validator.Object{tfvalidate.ExactlyOneChildSet(
			"alert_dismissal_details", "snooze_template", "alert_score_decrease_details",
			"alert_score_increase_details", "alert_score_specify_details", "change_status_details", "verify_details",
		)},
		Attributes: map[string]schema.Attribute{
			"alert_dismissal_details": action_templates.ReasonJustificationSchema("Dismiss the alert.",
				"The reason these alerts are being dismissed. Optional; empty string is treated as omitted.",
				"More detailed reasoning as to why these alerts are being dismissed. Optional; empty string is treated as omitted."),
			"snooze_template": action_templates.SnoozeSchema(),
			"alert_score_decrease_details": action_templates.ReasonJustificationSchema("Decrease the score of the alert.",
				"The reason these alerts are having their score decreased. Optional; empty string is treated as omitted.",
				scoreJustification),
			"alert_score_increase_details": action_templates.ReasonJustificationSchema("Increase the score of the alert.",
				"The reason these alerts are having their score increased. Optional; empty string is treated as omitted.",
				scoreJustification),
			"alert_score_specify_details": action_templates.ScoreSpecifySchema(scoreJustification),
			"change_status_details": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "Change the status of the alert.",
				Attributes: map[string]schema.Attribute{
					"status":        schema.StringAttribute{Required: true, Description: "New status: 'open' or 'in_progress'.", Validators: []validator.String{stringvalidator.OneOf("open", "in_progress")}},
					"reason":        action_templates.OptionalString("The reason the status is changed. Optional; empty string is treated as omitted."),
					"justification": action_templates.OptionalString("More detailed reasoning for the status change. Optional; empty string is treated as omitted."),
				},
			},
			"verify_details": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "Verify the alert. Set to `{}`; it has no settings.",
				Attributes:  map[string]schema.Attribute{},
			},
		},
	}
}

const scoreJustification = "More detailed reasoning as to why these alerts are having their score changed. Optional; empty string is treated as omitted."

func changeState(actionType int32, params map[string]interface{}) api_client.WorkflowAction {
	return api_client.WorkflowAction{Type: actionTypeChange, ActionType: actionType, Params: params}
}

func reasonParams(rj action_templates.ReasonJustification, extra map[string]interface{}) map[string]interface{} {
	params := extra
	setOptional(params, "reason", rj.Reason)
	setOptional(params, "justification", rj.Justification)
	return params
}

func changeStateToAPI(m *changeStateActionModel) (api_client.WorkflowAction, bool) {
	switch {
	case m.Dismissal != nil:
		return changeState(api_client.AutomationAlertDismissalID, reasonParams(*m.Dismissal, map[string]interface{}{})), true
	case m.Snooze != nil:
		rj := action_templates.ReasonJustification{Reason: m.Snooze.Reason, Justification: m.Snooze.Justification}
		return changeState(api_client.AutomationSnoozeID, reasonParams(rj, map[string]interface{}{"days": m.Snooze.Days.ValueInt64()})), true
	case m.ScoreDecrease != nil:
		return changeState(api_client.AutomationAlertScoreChangeID, reasonParams(*m.ScoreDecrease, map[string]interface{}{"decrease_orca_score": 1})), true
	case m.ScoreIncrease != nil:
		return changeState(api_client.AutomationAlertScoreChangeID, reasonParams(*m.ScoreIncrease, map[string]interface{}{"increase_orca_score": 1})), true
	case m.ChangeStatus != nil:
		rj := action_templates.ReasonJustification{Reason: m.ChangeStatus.Reason, Justification: m.ChangeStatus.Justification}
		return changeState(api_client.AutomationChangeStatusID, reasonParams(rj, map[string]interface{}{"status": m.ChangeStatus.Status.ValueString()})), true
	case m.Verify != nil:
		return changeState(api_client.AutomationVerifyID, map[string]interface{}{}), true
	case m.ScoreSpecify != nil:
		rj := action_templates.ReasonJustification{Reason: m.ScoreSpecify.Reason, Justification: m.ScoreSpecify.Justification}
		return changeState(api_client.AutomationAlertScoreChangeID, reasonParams(rj, map[string]interface{}{"change_orca_score": m.ScoreSpecify.NewScore.ValueFloat64()})), true
	}
	return api_client.WorkflowAction{}, false
}

func reasonJustification(params map[string]interface{}) action_templates.ReasonJustification {
	return action_templates.ReasonJustification{Reason: dataString(params, "reason"), Justification: dataString(params, "justification")}
}

func changeStateFromAPI(a api_client.WorkflowAction) (*changeStateActionModel, error) {
	switch a.ActionType {
	case api_client.AutomationAlertDismissalID:
		rj := reasonJustification(a.Params)
		return &changeStateActionModel{Dismissal: &rj}, nil
	case api_client.AutomationSnoozeID:
		days, _ := a.Params["days"].(float64)
		return &changeStateActionModel{Snooze: &action_templates.Snooze{
			Days:          types.Int64Value(int64(days)),
			Reason:        dataString(a.Params, "reason"),
			Justification: dataString(a.Params, "justification"),
		}}, nil
	case api_client.AutomationAlertScoreChangeID:
		return scoreChangeFromAPI(a.Params), nil
	case api_client.AutomationChangeStatusID:
		return &changeStateActionModel{ChangeStatus: &changeStatusModel{
			Status: dataString(a.Params, "status"), Reason: dataString(a.Params, "reason"), Justification: dataString(a.Params, "justification"),
		}}, nil
	case api_client.AutomationVerifyID:
		return &changeStateActionModel{Verify: &verifyModel{}}, nil
	}
	return nil, fmt.Errorf("change-state action type %d is not supported by this provider; manage this workflow in the Orca UI", a.ActionType)
}

func scoreChangeFromAPI(params map[string]interface{}) *changeStateActionModel {
	rj := reasonJustification(params)
	if _, ok := params["decrease_orca_score"]; ok {
		return &changeStateActionModel{ScoreDecrease: &rj}
	}
	if _, ok := params["increase_orca_score"]; ok {
		return &changeStateActionModel{ScoreIncrease: &rj}
	}
	score, ok := params["change_orca_score"].(float64)
	newScore := types.Float64Null()
	if ok {
		newScore = types.Float64Value(score)
	}
	return &changeStateActionModel{ScoreSpecify: &action_templates.ScoreSpecify{NewScore: newScore, Reason: rj.Reason, Justification: rj.Justification}}
}
