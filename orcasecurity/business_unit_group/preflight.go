package business_unit_group

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"terraform-provider-orcasecurity/orcasecurity/api_client"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.ResourceWithModifyPlan = &businessUnitGroupResource{}

type preflightResult struct {
	problems         []string
	unreadable       []string
	parentUnverified bool
	groupUnverified  bool
}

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

func isForbidden(err error) bool {
	var apiErr *api_client.APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden
}

func parentProblem(index map[string]api_client.BusinessUnitGroup, id string, global bool) (problem string, unverified bool) {
	group, ok := index[id]
	if !ok || group.ParentGroup == nil {
		return "", false
	}
	parent, ok := index[*group.ParentGroup]
	if !ok || parent.GlobalFilter == nil {
		return "", true
	}
	if *parent.GlobalFilter == global {
		return "", false
	}
	return fmt.Sprintf("its parent group %s is %s (detach this group from the parent group first)", parent.ID, describeGlobalFilter(*parent.GlobalFilter)), false
}

func memberProblems(index map[string]api_client.BusinessUnitGroup, members []string, global bool) preflightResult {
	var result preflightResult
	for _, memberID := range members {
		member, ok := index[memberID]
		switch {
		case !ok || member.GlobalFilter == nil:
			result.unreadable = append(result.unreadable, memberID)
		case *member.GlobalFilter != global:
			result.problems = append(result.problems, fmt.Sprintf("member %s is %s", memberID, describeGlobalFilter(*member.GlobalFilter)))
		}
	}
	return result
}

func incompatibilities(client *api_client.APIClient, id string, global bool, members []string) (preflightResult, error) {
	if id == "" && len(members) == 0 {
		return preflightResult{}, nil
	}
	index, err := client.ListBusinessUnitIndex()
	if err != nil {
		if isForbidden(err) {
			return preflightResult{unreadable: members, groupUnverified: id != ""}, nil
		}
		return preflightResult{}, err
	}
	result := memberProblems(index, members, global)
	if _, visible := index[id]; id != "" && !visible {
		result.groupUnverified = true
	}
	if id != "" {
		problem, unverified := parentProblem(index, id, global)
		result.parentUnverified = unverified
		if problem != "" {
			result.problems = append([]string{problem}, result.problems...)
		}
	}
	return result, nil
}

func incompatibilityText(global bool, problems []string) string {
	return fmt.Sprintf("global_filter is %t (%s) but %s. All members and the parent group must have the same global_filter as the group.",
		global, describeGlobalFilter(global), strings.Join(problems, "; "))
}

func unreadableText(ids []string) string {
	return fmt.Sprintf("Could not read business units %s to check their global_filter; skipping the check for them.", strings.Join(ids, ", "))
}

const groupSkippedText = "Could not read the group to check its global_filter; skipping the check for it."

const parentSkippedText = "Could not read the group's parent group to check its global_filter; skipping the check for it."

func warnUnverifiedGroup(result preflightResult, diags *diag.Diagnostics) {
	if result.groupUnverified {
		diags.AddWarning("Group not readable", groupSkippedText)
	}
	if result.parentUnverified {
		diags.AddWarning("Parent group not readable", parentSkippedText)
	}
}

func unverifiedError(result preflightResult) string {
	ids := strings.Join(result.unreadable, ", ")
	if result.groupUnverified {
		ids = strings.TrimPrefix(ids+", the group itself", ", ")
	}
	if result.parentUnverified {
		ids = strings.TrimPrefix(ids+", the group's parent group", ", ")
	}
	return fmt.Sprintf("Could not verify %s: not found or not visible to this token. Nothing was changed.", ids)
}

func (r *businessUnitGroupResource) preflight(id string, global bool, members []string, strict bool, diags *diag.Diagnostics) bool {
	result, err := incompatibilities(r.apiClient, id, global, members)
	if err != nil {
		diags.AddError("Error checking business unit group", "Could not check the members before writing: "+err.Error())
		return false
	}
	unverified := len(result.unreadable) > 0 || result.parentUnverified || result.groupUnverified
	if unverified && strict {
		diags.AddError("Business units cannot be verified", unverifiedError(result))
		return false
	}
	if len(result.unreadable) > 0 {
		diags.AddWarning("Business units not readable", unreadableText(result.unreadable))
	}
	warnUnverifiedGroup(result, diags)
	if len(result.problems) > 0 {
		diags.AddError("Incompatible business unit group", incompatibilityText(global, result.problems)+" Nothing was changed.")
		return false
	}
	return true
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
	result, err := incompatibilities(r.apiClient, state.ID.ValueString(), global, knownMembers(plan.AttachedBusinessUnits))
	if err != nil {
		resp.Diagnostics.AddWarning("Could not check the business unit group", "The members could not be checked during planning and will be checked again when applying: "+err.Error())
		return
	}
	if len(result.unreadable) > 0 {
		resp.Diagnostics.AddWarning("Business units not readable", unreadableText(result.unreadable))
	}
	warnUnverifiedGroup(result, &resp.Diagnostics)
	if len(result.problems) > 0 {
		resp.Diagnostics.AddWarning("Business unit group may be incompatible",
			incompatibilityText(global, result.problems)+" This is checked again when applying; nothing is changed if it is still incompatible.")
	}
}
