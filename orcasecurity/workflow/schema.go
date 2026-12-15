package workflow

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"terraform-provider-orcasecurity/orcasecurity/tfvalidate"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var siemTokenPattern = regexp.MustCompile(`^(?:` + strings.Trim(uuidPattern.String(), "^$") + `)?$`)

const maxWaitSeconds = 60 * 60 * 24 * 365

func stepSchema() schema.NestedAttributeObject {
	return schema.NestedAttributeObject{
		Validators: []validator.Object{tfvalidate.ExactlyOneChildSet(
			string(kindIntegration), string(kindChangeState), string(kindAiFixPr), string(kindCondition),
			string(kindSwitch), string(kindLlmCondition), string(kindWait), string(kindEnd),
		)},
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:    true,
				Description: "Step ID, unique within the workflow. `start` and every `next` refer to it.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "Display label of the step (at most 100 characters).",
				Validators:  []validator.String{stringvalidator.LengthAtMost(100)},
			},
			"next": schema.StringAttribute{
				Optional:    true,
				Description: "ID of the step that runs after this one. Required on integration, change-state, AI fix and wait steps; not allowed on `condition`, `switch`, `llm_condition` and `end` steps.",
			},
			string(kindIntegration):  integrationSchema(),
			string(kindChangeState):  changeStateSchema(),
			string(kindAiFixPr):      aiFixPrSchema(),
			string(kindSwitch):       switchSchema(),
			string(kindLlmCondition): llmConditionSchema(),
			string(kindCondition): schema.SingleNestedAttribute{
				Optional:    true,
				Description: "Branches the workflow: runs `case.next` when the alert matches `case.query`, otherwise `default`. The step must not set `next`.",
				Attributes: map[string]schema.Attribute{
					"case": schema.SingleNestedAttribute{
						Required:    true,
						Description: "The single condition case.",
						Attributes: map[string]schema.Attribute{
							"query": schema.StringAttribute{
								CustomType:  jsontypes.NormalizedType{},
								Required:    true,
								Description: "Sonar query as a JSON string, evaluated against the alert.",
							},
							"next": schema.StringAttribute{Required: true, Description: "ID of the step that runs when the query matches."},
						},
					},
					"default": schema.StringAttribute{Required: true, Description: "ID of the step that runs when the query does not match."},
				},
			},
			string(kindWait): schema.SingleNestedAttribute{
				Optional:    true,
				Description: "Pauses the workflow.",
				Attributes: map[string]schema.Attribute{
					"seconds": schema.Int64Attribute{
						Required:    true,
						Description: "Seconds to wait (0 to 31536000, one year).",
						Validators:  []validator.Int64{int64validator.Between(0, maxWaitSeconds)},
					},
				},
			},
			string(kindEnd): schema.SingleNestedAttribute{
				Optional:    true,
				Description: "Terminates the workflow. Set to `{}`. A workflow has exactly one end step and every branch must lead to it. The step must not set `next`.",
				Attributes:  map[string]schema.Attribute{},
			},
		},
	}
}

func (r *workflowResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Provides a workflow, which replaces automations. A workflow runs a graph of steps on every alert matching its trigger query.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Workflow ID.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"organization_id": schema.StringAttribute{
				Computed:      true,
				Description:   "ID of the organization that owns the workflow.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"version": schema.Int64Attribute{
				Computed:      true,
				Description:   "Version of the workflow definition. Every change to `start`, `steps` or `siem_token` creates a new version; other changes keep it.",
				PlanModifiers: []planmodifier.Int64{versionUnlessDefinitionChanges{}},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Workflow name, unique within the organization.",
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 1024)},
			},
			"description": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Workflow description. Changes made in the Orca UI are adopted when omitted; set to an empty string to clear it.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Workflow status. Valid values: 'enabled', 'disabled'. Enabling requires business units unless the workflow is global. Changes made in the Orca UI are adopted when omitted.",
				Validators:    []validator.String{stringvalidator.OneOf("enabled", "disabled")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"business_units": schema.SetAttribute{
				Optional:      true,
				Computed:      true,
				ElementType:   types.StringType,
				Description:   "IDs of the business units the workflow applies to. An empty set makes the workflow global. The business units of a workflow cannot be changed in place: changing this value replaces the workflow. Omit it to keep the current ones.",
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown(), setplanmodifier.RequiresReplace()},
			},
			"end_time": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "End time for the workflow as an RFC 3339 timestamp, for example `2030-01-31T23:59:59Z`. The workflow stops triggering new runs after this time. Changes made in the Orca UI are adopted when omitted; set to an empty string to clear it.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Validators:    []validator.String{rfc3339OrEmpty{}},
			},
			"siem_token": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "ID of the Orca API token a SIEM uses to pull the alerts matching the trigger query (the API token step of the workflow builder in the Orca UI). A token can serve one workflow. Changes made in the Orca UI are adopted when omitted; set to an empty string to detach it.",
				Validators:    []validator.String{stringvalidator.RegexMatches(siemTokenPattern, "must be a UUID or an empty string")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"priority": schema.Int64Attribute{
				Description: "Evaluation-order priority (1 = evaluated first). Priorities form a single global " +
					"ordering across all workflows in the organization; the server renumbers other workflows " +
					"whenever one moves. Omit to leave ordering unmanaged by Terraform. Setting it requires a " +
					"token with the global Rules Create (admin) permission. A value above the organization's " +
					"current highest priority is clamped by the server: on create Terraform warns, on update " +
					"the apply fails and reports the actual placement.",
				Optional:   true,
				Validators: []validator.Int64{int64validator.AtLeast(1)},
			},
			"apply_on_existing": schema.BoolAttribute{
				Optional:    true,
				Description: "When true, the write that carries it also applies the workflow to existing alerts matching the trigger. Sent with the create or update request only; it is not stored or read back.",
			},
			"trigger": schema.SingleNestedAttribute{
				Required:    true,
				Description: "What starts the workflow.",
				Attributes: map[string]schema.Attribute{
					"sonar_query": schema.StringAttribute{
						CustomType:  jsontypes.NormalizedType{},
						Required:    true,
						Description: "Sonar query as a JSON string selecting the alerts the workflow runs on.",
					},
				},
			},
			"start": schema.StringAttribute{
				Required:    true,
				Description: "ID of the first step.",
			},
			"steps": schema.ListNestedAttribute{
				Required:     true,
				Description:  "The steps of the workflow. Each step sets exactly one step type.",
				NestedObject: stepSchema(),
			},
		},
	}
}

type rfc3339OrEmpty struct{}

func (rfc3339OrEmpty) Description(context.Context) string {
	return "must be an RFC 3339 timestamp or an empty string"
}

func (v rfc3339OrEmpty) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (rfc3339OrEmpty) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || req.ConfigValue.ValueString() == "" {
		return
	}
	if _, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid end_time", fmt.Sprintf("%q is not an RFC 3339 timestamp such as 2030-01-31T23:59:59Z.", req.ConfigValue.ValueString()))
	}
}
