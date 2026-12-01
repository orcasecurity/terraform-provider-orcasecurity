package business_unit_group

import (
	"context"
	"fmt"
	"strings"

	"terraform-provider-orcasecurity/orcasecurity/api_client"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.ResourceWithModifyPlan = &businessUnitGroupResource{}

func knownMembers(set types.Set) []string {
	var ids []string
	for _, element := range set.Elements() {
		if value, ok := element.(types.String); ok && !value.IsUnknown() && !value.IsNull() {
			ids = append(ids, value.ValueString())
		}
	}
	return ids
}

func describeGlobalFilter(global bool) string {
	if global {
		return "global"
	}
	return "private"
}

// Members and the parent group must share the group's global_filter, and the server only rejects a
// mismatch after the members were detached, so check it before any write.
func incompatibilities(client *api_client.APIClient, id string, global bool, members []string) ([]string, error) {
	var problems []string
	if id != "" {
		group, err := client.GetBusinessUnitGroup(id)
		if err != nil {
			return nil, err
		}
		if group != nil && group.ParentGroup != nil {
			parent, err := client.GetBusinessUnitGroup(*group.ParentGroup)
			if err != nil {
				return nil, err
			}
			if parent != nil && parent.GlobalFilter != nil && *parent.GlobalFilter != global {
				problems = append(problems, fmt.Sprintf("its parent group %s is %s", parent.ID, describeGlobalFilter(*parent.GlobalFilter)))
			}
		}
	}
	for _, memberID := range members {
		member, err := client.GetBusinessUnitGroup(memberID)
		if err != nil {
			return nil, err
		}
		if member != nil && member.GlobalFilter != nil && *member.GlobalFilter != global {
			problems = append(problems, fmt.Sprintf("member %s is %s", memberID, describeGlobalFilter(*member.GlobalFilter)))
		}
	}
	return problems, nil
}

func incompatibilityError(global bool, problems []string) string {
	return fmt.Sprintf("global_filter is %t (%s) but %s. All members and the parent group must have the same global_filter as the group. Nothing was changed.",
		global, describeGlobalFilter(global), strings.Join(problems, "; "))
}

func (r *businessUnitGroupResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || req.Config.Raw.IsNull() || r.apiClient == nil {
		return
	}
	var plan, state businessUnitGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if !req.State.Raw.IsNull() {
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	}
	if resp.Diagnostics.HasError() || plan.GlobalFilter.IsUnknown() || plan.GlobalFilter.IsNull() {
		return
	}
	if plan.GlobalFilter.Equal(state.GlobalFilter) && plan.AttachedBusinessUnits.Equal(state.AttachedBusinessUnits) {
		return
	}
	global := plan.GlobalFilter.ValueBool()
	problems, err := incompatibilities(r.apiClient, state.ID.ValueString(), global, knownMembers(plan.AttachedBusinessUnits))
	if err != nil {
		return
	}
	if len(problems) > 0 {
		resp.Diagnostics.AddError("Incompatible business unit group", incompatibilityError(global, problems))
	}
}
