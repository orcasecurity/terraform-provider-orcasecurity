package workflow

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type versionUnlessDefinitionChanges struct{}

func (versionUnlessDefinitionChanges) Description(context.Context) string {
	return "Keeps the version from state unless start, steps or trigger change."
}

func (m versionUnlessDefinitionChanges) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (versionUnlessDefinitionChanges) PlanModifyInt64(ctx context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if req.State.Raw.IsNull() || req.StateValue.IsNull() {
		return
	}
	var planStart, stateStart types.String
	var planSteps, stateSteps types.List
	var planTrigger, stateTrigger types.Object
	var planToken, stateToken types.String
	for _, pair := range []struct {
		name        string
		plan, state any
	}{
		{"start", &planStart, &stateStart},
		{stepsAttr, &planSteps, &stateSteps},
		{"trigger", &planTrigger, &stateTrigger},
		{"siem_token", &planToken, &stateToken},
	} {
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(pair.name), pair.plan)...)
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(pair.name), pair.state)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if planStart.Equal(stateStart) && planSteps.Equal(stateSteps) && planTrigger.Equal(stateTrigger) &&
		(planToken.IsUnknown() || strings.EqualFold(planToken.ValueString(), stateToken.ValueString())) {
		resp.PlanValue = req.StateValue
	}
}
