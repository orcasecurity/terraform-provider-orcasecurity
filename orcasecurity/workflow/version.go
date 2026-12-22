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
	return "Keeps the version from state unless start, steps or siem_token change."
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
	var configToken, stateToken types.String
	for _, pair := range []struct {
		name        string
		plan, state any
	}{
		{"start", &planStart, &stateStart},
		{stepsAttr, &planSteps, &stateSteps},
	} {
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(pair.name), pair.plan)...)
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(pair.name), pair.state)...)
	}
	// siem_token is Optional+Computed: its planned value is still unknown here when the config omits it.
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("siem_token"), &configToken)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("siem_token"), &stateToken)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tokenKept := configToken.IsNull() ||
		(!configToken.IsUnknown() && strings.EqualFold(configToken.ValueString(), stateToken.ValueString()))
	if planStart.Equal(stateStart) && planSteps.Equal(stateSteps) && tokenKept {
		resp.PlanValue = req.StateValue
	}
}
