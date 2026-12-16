package workflow

import (
	"bytes"
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"terraform-provider-orcasecurity/orcasecurity/api_client"
	"terraform-provider-orcasecurity/orcasecurity/integrations_common"
	"terraform-provider-orcasecurity/orcasecurity/internal/createrecovery"
	"terraform-provider-orcasecurity/orcasecurity/tfconv"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var (
	_ resource.Resource                   = &workflowResource{}
	_ resource.ResourceWithConfigure      = &workflowResource{}
	_ resource.ResourceWithImportState    = &workflowResource{}
	_ resource.ResourceWithValidateConfig = &workflowResource{}
)

type workflowResource struct {
	apiClient *api_client.APIClient
}

const errBuildingWorkflow = "Error building workflow"

func NewWorkflowResource() resource.Resource {
	return &workflowResource{}
}

func (r *workflowResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workflow"
}

func (r *workflowResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	r.apiClient = req.ProviderData.(*api_client.APIClient)
}

func (r *workflowResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func businessUnitSet(ids []string) types.Set {
	if ids == nil {
		ids = []string{}
	}
	set, _ := types.SetValueFrom(context.Background(), types.StringType, ids)
	return set
}

func normalizeStatus(status string) string {
	if status == "enabled" {
		return status
	}
	return "disabled"
}

func knownStringPtr(t types.String) *string {
	if !tfconv.Known(t) {
		return nil
	}
	v := t.ValueString()
	return &v
}

func endTimeToAPI(t types.String) (value *string, clearValue bool) {
	value = knownStringPtr(t)
	if value != nil && *value == "" {
		return nil, true
	}
	return value, false
}

func scalarsToAPI(m *workflowModel) (api_client.Workflow, error) {
	trigger, err := triggerToAPI(m.Trigger)
	if err != nil {
		return api_client.Workflow{}, err
	}
	endTime, clearEndTime := endTimeToAPI(m.EndTime)
	return api_client.Workflow{
		Name:          m.Name.ValueString(),
		Description:   knownStringPtr(m.Description),
		BusinessUnits: tfconv.SetToStringSlice(m.BusinessUnits),
		EndTime:       endTime,
		ClearEndTime:  clearEndTime,
		Trigger:       trigger,
	}, nil
}

func modelFromAPI(w *api_client.Workflow, prior *workflowModel) (workflowModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	if w.Definition == nil {
		diags.AddError("Workflow has no definition", fmt.Sprintf("Workflow %s has no active version.", w.ID))
		return *prior, diags
	}
	model := workflowModel{
		ID:              types.StringValue(w.ID),
		Name:            types.StringValue(w.Name),
		Description:     types.StringValue(w.DescriptionText()),
		Status:          types.StringValue(normalizeStatus(w.Status)),
		BusinessUnits:   businessUnitSet(w.BusinessUnits),
		EndTime:         types.StringValue(""),
		Priority:        prior.Priority,
		Version:         types.Int64PointerValue(w.Version),
		OrganizationID:  types.StringValue(w.OrganizationID),
		ApplyOnExisting: prior.ApplyOnExisting,
		Start:           types.StringValue(w.Definition.Start),
		SiemToken:       siemTokenOf(w, prior.SiemToken),
	}
	if w.EndTime != nil {
		model.EndTime = tfconv.NormalizeEndTime(prior.EndTime, *w.EndTime)
	}
	refreshPriority(&model, w)

	planned := jsontypes.NewNormalizedNull()
	if prior.Trigger != nil {
		planned = prior.Trigger.SonarQuery
	}
	query, queryDiags := integrations_common.EncodeJSONField(w.Trigger.SonarQuery, planned)
	diags.Append(queryDiags...)
	model.Trigger = &triggerModel{SonarQuery: query}

	steps, stepDiags := stepsFromAPI(context.Background(), w.Definition.Steps, prior.Steps)
	diags.Append(stepDiags...)
	model.Steps = steps

	return model, diags
}

func (r *workflowResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var start types.String
	var steps types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("start"), &start)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(stepsAttr), &steps)...)
	if resp.Diagnostics.HasError() || start.IsUnknown() || start.IsNull() || steps.IsUnknown() || steps.IsNull() {
		return
	}
	graph := make([]graphStep, 0, len(steps.Elements()))
	for _, element := range steps.Elements() {
		obj, ok := element.(types.Object)
		if !ok || obj.IsUnknown() || obj.IsNull() {
			return
		}
		graph = append(graph, graphStepFromConfig(obj))
	}
	for _, problem := range validateGraph(start.ValueString(), graph) {
		target := path.Root("start")
		if problem.Index >= 0 {
			target = stepFieldPath(path.Root(stepsAttr).AtListIndex(problem.Index), problem.Field)
		} else if problem.Field == stepsAttr {
			target = path.Root(stepsAttr)
		}
		resp.Diagnostics.AddAttributeError(target, "Invalid workflow graph", problem.Message)
	}
}

func stepFieldPath(base path.Path, field string) path.Path {
	for _, part := range strings.Split(field, ".") {
		name, rest, indexed := strings.Cut(part, "[")
		base = base.AtName(name)
		if indexed {
			if i, err := strconv.Atoi(strings.TrimSuffix(rest, "]")); err == nil {
				base = base.AtListIndex(i)
			}
		}
	}
	return base
}

func objectAttr(obj types.Object, name string) types.Object {
	v, _ := obj.Attributes()[name].(types.Object)
	return v
}

func stringAttr(obj types.Object, name string) types.String {
	v, ok := obj.Attributes()[name].(types.String)
	if !ok {
		return types.StringNull()
	}
	return v
}

func graphStepFromConfig(obj types.Object) graphStep {
	id, next := stringAttr(obj, "id"), stringAttr(obj, "next")
	step := graphStep{ID: id.ValueString(), Next: next.ValueString(), NextSet: !next.IsNull(), Unknown: id.IsUnknown() || next.IsUnknown()}
	for _, kind := range []stepKind{kindIntegration, kindChangeState, kindAiFixPr, kindCondition, kindSwitch, kindLlmCondition, kindWait, kindEnd} {
		attr, present := obj.Attributes()[string(kind)].(types.Object)
		if !present {
			continue
		}
		if attr.IsUnknown() {
			step.Unknown = true
		}
		if attr.IsNull() || attr.IsUnknown() {
			continue
		}
		step.Kind = kind
		if step.branches() {
			step.Targets, step.Unknown = branchTargets(kind, attr, step.Unknown)
		}
	}
	return step
}

func conditionTargets(condition types.Object, unknown bool) ([]graphTarget, bool) {
	caseNext := stringAttr(objectAttr(condition, "case"), "next")
	def := stringAttr(condition, "default")
	if caseNext.IsUnknown() || def.IsUnknown() {
		unknown = true
	}
	return []graphTarget{{"condition.case.next", caseNext.ValueString()}, {"condition.default", def.ValueString()}}, unknown
}

func (r *workflowResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan workflowModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, err := scalarsToAPI(&plan)
	if err == nil {
		body.Definition, err = definitionToAPI(&plan)
	}
	if err != nil {
		resp.Diagnostics.AddError(errBuildingWorkflow, err.Error())
		return
	}
	if tfconv.Known(plan.Status) {
		body.Status = plan.Status.ValueString()
	}

	instance, err := createrecovery.Run(ctx, r.apiClient.WorkflowCreateOp(body, tfconv.BoolIsTrue(plan.ApplyOnExisting)), &resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error creating workflow", "Could not create workflow: "+withAIHint(err))
		return
	}
	if instance == nil {
		resp.Diagnostics.AddError("Error creating workflow", "Could not create workflow: received nil instance from API")
		return
	}

	applyComputed(&plan, instance)
	resp.Diagnostics.Append(r.applyPlanPriorityOnCreate(&plan, instance)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func applyComputed(plan *workflowModel, instance *api_client.Workflow) {
	plan.ID = types.StringValue(instance.ID)
	plan.OrganizationID = types.StringValue(instance.OrganizationID)
	plan.Version = types.Int64PointerValue(instance.Version)
	plan.Status = types.StringValue(normalizeStatus(instance.Status))
	if plan.BusinessUnits.IsUnknown() || plan.BusinessUnits.IsNull() {
		plan.BusinessUnits = businessUnitSet(instance.BusinessUnits)
	}
	if plan.SiemToken.IsUnknown() {
		plan.SiemToken = siemTokenOf(instance, types.StringNull())
	}
	if plan.Description.IsUnknown() {
		plan.Description = types.StringValue(instance.DescriptionText())
	}
	switch {
	case instance.EndTime != nil:
		plan.EndTime = tfconv.NormalizeEndTime(plan.EndTime, *instance.EndTime)
	default:
		plan.EndTime = types.StringValue("")
	}
}

func (r *workflowResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state workflowModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	instance, err := r.apiClient.GetWorkflow(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading workflow", fmt.Sprintf("Could not read workflow ID %s: %s", state.ID.ValueString(), err))
		return
	}
	if instance == nil {
		tflog.Warn(ctx, fmt.Sprintf("Workflow %s is missing on the remote side.", state.ID.ValueString()))
		resp.State.RemoveResource(ctx)
		return
	}
	model, diags := modelFromAPI(instance, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func scalarsChanged(plan, state *workflowModel) (bool, error) {
	planned, err := scalarsToAPI(plan)
	if err != nil {
		return false, err
	}
	current, err := scalarsToAPI(state)
	if err != nil {
		return true, nil
	}
	if !reflect.DeepEqual(planned, current) {
		return true, nil
	}
	return !plan.Status.Equal(state.Status), nil
}

func (r *workflowResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state workflowModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	plan.OrganizationID = state.OrganizationID

	changed, err := scalarsChanged(&plan, &state)
	var definitionDiffers bool
	if err == nil {
		definitionDiffers, err = definitionChanged(&plan, &state)
	}
	if err != nil {
		resp.Diagnostics.AddError(errBuildingWorkflow, err.Error())
		return
	}

	var instance *api_client.Workflow
	if changed || definitionDiffers {
		instance = r.patch(&plan, &state, definitionDiffers, &resp.Diagnostics)
	} else {
		instance, err = r.apiClient.GetWorkflow(plan.ID.ValueString())
		if err == nil && instance == nil {
			err = fmt.Errorf("workflow not found")
		}
		if err != nil {
			resp.Diagnostics.AddError("Error reading workflow", fmt.Sprintf("Could not read workflow ID %s: %s", plan.ID.ValueString(), err))
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	applyComputed(&plan, instance)
	resp.Diagnostics.Append(r.resolvePlanPriorityOnUpdate(&plan, instance)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *workflowResource) patch(plan, state *workflowModel, withDefinition bool, diags *diag.Diagnostics) *api_client.Workflow {
	body, err := scalarsToAPI(plan)
	if err == nil && withDefinition {
		body.Definition, err = definitionToAPI(plan)
	}
	if err != nil {
		diags.AddError(errBuildingWorkflow, err.Error())
		return nil
	}
	if !plan.Status.Equal(state.Status) {
		body.Status = plan.Status.ValueString()
	}
	if plan.Description.Equal(state.Description) {
		body.Description = nil
	}
	if plan.EndTime.Equal(state.EndTime) {
		body.EndTime, body.ClearEndTime = nil, false
	}
	reapply := tfconv.BoolIsTrue(plan.ApplyOnExisting) && (withDefinition || triggerChanged(plan.Trigger, state.Trigger))
	instance, err := r.apiClient.UpdateWorkflow(plan.ID.ValueString(), body, reapply)
	if err != nil {
		diags.AddError("Error updating workflow", fmt.Sprintf("Could not update workflow ID %s: %s", plan.ID.ValueString(), withAIHint(err)))
		return nil
	}
	return instance
}

func triggerChanged(plan, state *triggerModel) bool {
	if plan == nil || state == nil {
		return plan != state
	}
	planned, err := decodeQuery(plan.SonarQuery, "trigger.sonar_query")
	if err != nil {
		return true
	}
	current, err := decodeQuery(state.SonarQuery, "trigger.sonar_query")
	return err != nil || !bytes.Equal(planned, current)
}

func (r *workflowResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state workflowModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.apiClient.DeleteWorkflow(state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting workflow", "Could not delete workflow, unexpected error: "+err.Error())
	}
}

func withAIHint(err error) string {
	text := err.Error()
	if strings.Contains(text, "ai_features_disabled") || strings.Contains(strings.ToLower(text), "ai features are not enabled") {
		return text + "\n\nAI features are not enabled for this organization, so llm_condition steps cannot be saved. Enable them in Orca or remove the llm_condition steps."
	}
	return text
}

func siemTokenOf(w *api_client.Workflow, prior types.String) types.String {
	value := ""
	switch {
	case w.SiemToken != nil && *w.SiemToken != "":
		value = *w.SiemToken
	case w.Definition != nil:
		value = w.Definition.SiemToken
	}
	if tfconv.Known(prior) && strings.EqualFold(prior.ValueString(), value) {
		return prior
	}
	return types.StringValue(value)
}
