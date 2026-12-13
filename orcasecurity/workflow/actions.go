package workflow

import (
	"context"
	"fmt"
	"reflect"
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

type integrationSpec struct {
	attr       string
	actionType int32
	schema     schema.SingleNestedAttribute
	encode     func(v any) (data map[string]interface{}, externalConfigID *string)
	decode     func(data map[string]interface{}, externalConfigID *string) any
}

var optionalConfigAttrs = map[string]bool{"sumo_logic_template": true, "chronicle_template": true}

var integrationSpecs = buildIntegrationSpecs()

var (
	integrationSpecByAttr = indexSpecs()
	integrationFieldIndex = integrationFieldIndexes()
)

func indexSpecs() map[string]integrationSpec {
	out := make(map[string]integrationSpec, len(integrationSpecs))
	for _, s := range integrationSpecs {
		out[s.attr] = s
	}
	return out
}

func integrationFieldIndexes() map[string][]int {
	out := map[string][]int{}
	t := reflect.TypeOf(integrationActionModel{})
	for i := 0; i < t.NumField(); i++ {
		out[t.Field(i).Tag.Get("tfsdk")] = []int{i}
	}
	return out
}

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

func externalConfigSpec(attr, label string, actionType int32) integrationSpec {
	return integrationSpec{
		attr:       attr,
		actionType: actionType,
		schema:     action_templates.ExternalConfigSchema(label, stepSubject, !optionalConfigAttrs[attr]),
		encode: func(v any) (map[string]interface{}, *string) {
			return map[string]interface{}{}, stringPtr(v.(*action_templates.ExternalConfig).ExternalConfigID)
		},
		decode: func(_ map[string]interface{}, ext *string) any {
			return &action_templates.ExternalConfig{ExternalConfigID: tfconv.StringPtrOrNull(ext)}
		},
	}
}

func parentSpec(attr, label string, actionType int32) integrationSpec {
	return integrationSpec{
		attr:       attr,
		actionType: actionType,
		schema:     action_templates.ExternalConfigWithParentSchema(label, stepSubject, "Automatically nest under this parent issue."),
		encode: func(v any) (map[string]interface{}, *string) {
			m := v.(*action_templates.ExternalConfigWithParent)
			data := map[string]interface{}{}
			setOptional(data, "parent_id", m.ParentIssueID)
			return data, stringPtr(m.ExternalConfigID)
		},
		decode: func(data map[string]interface{}, ext *string) any {
			return &action_templates.ExternalConfigWithParent{ExternalConfigID: tfconv.StringPtrOrNull(ext), ParentIssueID: dataString(data, "parent_id")}
		},
	}
}

func datadogSpec() integrationSpec {
	return integrationSpec{
		attr:       "datadog_template",
		actionType: api_client.AutomationDatadogID,
		schema:     action_templates.DatadogSchema(stepSubject, false),
		encode: func(v any) (map[string]interface{}, *string) {
			m := v.(*action_templates.Datadog)
			return map[string]interface{}{"type": m.Type.ValueString()}, stringPtr(m.ExternalConfigID)
		},
		decode: func(data map[string]interface{}, ext *string) any {
			return &action_templates.Datadog{ExternalConfigID: tfconv.StringPtrOrNull(ext), Type: dataString(data, "type")}
		},
	}
}

func remediationSpec() integrationSpec {
	return integrationSpec{
		attr:       "remediation_template",
		actionType: api_client.AutomationRemediationID,
		schema: schema.SingleNestedAttribute{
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
		encode: func(v any) (map[string]interface{}, *string) {
			m := v.(*remediationModel)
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
		decode: func(data map[string]interface{}, _ *string) any {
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
	}
}

var remediationPairType = types.ObjectType{AttrTypes: map[string]attr.Type{"alert_type": types.StringType, "action": types.StringType}}

func emailSpec() integrationSpec {
	return integrationSpec{
		attr:       "email_template",
		actionType: api_client.AutomationEmailID,
		schema: schema.SingleNestedAttribute{
			Optional:    true,
			Description: "Email settings. Provide `email` recipients, `asset_tag_keys` or `custom_tag_keys` recipients, an email template via `external_config_id`, or any combination.",
			Validators:  []validator.Object{emailTarget{}},
			Attributes: map[string]schema.Attribute{
				"email": schema.ListAttribute{
					ElementType: types.StringType,
					Optional:    true,
					Description: "Email addresses to send the alerts to.",
					Validators:  []validator.List{nonEmptyOrOmitted{}},
				},
				"asset_tag_keys": schema.ListAttribute{
					ElementType: types.StringType,
					Optional:    true,
					Description: "Asset tag keys whose values are used to derive the email recipients.",
					Validators:  []validator.List{nonEmptyOrOmitted{}},
				},
				"custom_tag_keys": schema.ListAttribute{
					ElementType: types.StringType,
					Optional:    true,
					Description: "Custom tag keys whose values are used to derive the email recipients.",
					Validators:  []validator.List{nonEmptyOrOmitted{}},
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
	}
}

type nonEmptyOrOmitted struct{}

func (nonEmptyOrOmitted) Description(context.Context) string {
	return "must contain at least one element; omit the attribute instead of setting an empty list"
}

func (v nonEmptyOrOmitted) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v nonEmptyOrOmitted) ValidateList(ctx context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || len(req.ConfigValue.Elements()) > 0 {
		return
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Empty list", "An empty list is not allowed here; omit the attribute instead.")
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

func encodeEmail(v any) (map[string]interface{}, *string) {
	m := v.(*emailModel)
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

func decodeEmail(data map[string]interface{}, ext *string) any {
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

func aiAgentSpec() integrationSpec {
	return integrationSpec{
		attr:       "ai_agent_template",
		actionType: aiAgentActionTypeID,
		schema: schema.SingleNestedAttribute{
			Optional:    true,
			Description: "Run an AI agent on the alert. Set exactly one of `custom_agent_id` or `core_agent_id`.",
			Validators:  []validator.Object{tfvalidate.ExactlyOneChildSet("custom_agent_id", "core_agent_id")},
			Attributes: map[string]schema.Attribute{
				"custom_agent_id": schema.StringAttribute{Optional: true, Description: "UUID of a custom agent."},
				"core_agent_id":   schema.StringAttribute{Optional: true, Description: "ID of a core agent."},
			},
		},
		encode: func(v any) (map[string]interface{}, *string) {
			m := v.(*aiAgentModel)
			data := map[string]interface{}{}
			setOptional(data, "custom_agent_id", m.CustomAgentID)
			setOptional(data, "core_agent_id", m.CoreAgentID)
			return data, nil
		},
		decode: func(data map[string]interface{}, _ *string) any {
			return &aiAgentModel{CustomAgentID: dataString(data, "custom_agent_id"), CoreAgentID: dataString(data, "core_agent_id")}
		},
	}
}

var serviceNowTypes = map[string]string{"servicenow_incidents_template": "ITSM", "servicenow_si_incidents_template": "SIR"}

func encodeWithType(incidentType string, inner func(v any) (map[string]interface{}, *string)) func(v any) (map[string]interface{}, *string) {
	return func(v any) (map[string]interface{}, *string) {
		data, ext := inner(v)
		data["type"] = incidentType
		return data, ext
	}
}

func buildIntegrationSpecs() []integrationSpec {
	var specs []integrationSpec
	for _, s := range action_templates.ExternalConfigSpecs {
		spec := externalConfigSpec(s.Attr, s.Label, s.ActionType)
		if incidentType, ok := serviceNowTypes[s.Attr]; ok {
			spec.encode = encodeWithType(incidentType, spec.encode)
		}
		specs = append(specs, spec)
	}
	return append(specs,
		externalConfigSpec("lambda_template", "AWS Lambda", api_client.AutomationAwsLambdaID),
		externalConfigSpec("azure_devops_template", "Azure DevOps", api_client.AutomationAzureDevopsID),
		parentSpec("jira_cloud_template", "Jira Cloud", api_client.AutomationJiraID),
		parentSpec("jira_server_template", "Jira Server", api_client.AutomationJiraServerID),
		datadogSpec(),
		remediationSpec(),
		emailSpec(),
		aiAgentSpec(),
	)
}

func integrationSchema() schema.SingleNestedAttribute {
	attrs := make(map[string]schema.Attribute, len(integrationSpecs))
	names := make([]string, 0, len(integrationSpecs))
	for _, s := range integrationSpecs {
		attrs[s.attr] = s.schema
		names = append(names, s.attr)
	}
	return schema.SingleNestedAttribute{
		Optional:    true,
		Description: "Runs an integration. Set exactly one integration template.",
		Validators:  []validator.Object{tfvalidate.ExactlyOneChildSet(names...)},
		Attributes:  attrs,
	}
}

func integrationToAPI(m *integrationActionModel) (api_client.WorkflowAction, bool) {
	v := reflect.ValueOf(m).Elem()
	t := v.Type()
	for i := 0; i < v.NumField(); i++ {
		spec, ok := integrationSpecByAttr[t.Field(i).Tag.Get("tfsdk")]
		if !ok || v.Field(i).IsNil() {
			continue
		}
		data, ext := spec.encode(v.Field(i).Interface())
		return api_client.WorkflowAction{
			Type:       actionTypeIntegr,
			ActionType: spec.actionType,
			Params:     map[string]interface{}{"data": data, "external_config_id": ext},
		}, true
	}
	return api_client.WorkflowAction{}, false
}

func integrationFromAPI(a api_client.WorkflowAction) (*integrationActionModel, error) {
	for _, spec := range integrationSpecs {
		if spec.actionType != a.ActionType {
			continue
		}
		data, _ := a.Params["data"].(map[string]interface{})
		var ext *string
		if s, ok := a.Params["external_config_id"].(string); ok && s != "" {
			ext = &s
		}
		model := &integrationActionModel{}
		reflect.ValueOf(model).Elem().FieldByIndex(integrationFieldIndex[spec.attr]).Set(reflect.ValueOf(spec.decode(data, ext)))
		return model, nil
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
