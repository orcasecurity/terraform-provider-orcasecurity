package workflow

import (
	"fmt"
	"terraform-provider-orcasecurity/orcasecurity/api_client"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func (r *workflowResource) applyPriority(id string, requested int64) (int64, error) {
	instance, err := r.apiClient.SetWorkflowPriority(id, requested)
	if err != nil {
		return 0, err
	}
	if instance == nil || instance.Priority == nil {
		return 0, fmt.Errorf("priority endpoint returned no priority value")
	}
	return *instance.Priority, nil
}

func clampErrorDetail(requested, actual int64) string {
	return fmt.Sprintf(
		"priority %d exceeds the organization's current highest priority; the server placed the workflow at priority %d. "+
			"Align priority in the configuration and re-apply.",
		requested, actual)
}

// Untracked priority stays null so external reordering is not drift for configurations that never set it.
func refreshPriority(state *workflowModel, instance *api_client.Workflow) {
	if state.Priority.IsNull() {
		return
	}
	state.Priority = types.Int64PointerValue(instance.Priority)
}

// Failures are warnings: a Create error would taint the freshly created workflow. State keeps the planned
// value so the next refresh surfaces the real one and the next apply retries.
func (r *workflowResource) applyPlanPriorityOnCreate(plan *workflowModel, instance *api_client.Workflow) diag.Diagnostics {
	var diags diag.Diagnostics
	if plan.Priority.IsNull() || plan.Priority.IsUnknown() {
		return diags
	}
	requested := plan.Priority.ValueInt64()
	actual, err := r.applyPriority(instance.ID, requested)
	switch {
	case err != nil:
		diags.AddWarning("Workflow created, but priority was not set",
			fmt.Sprintf("Workflow %s was created, but setting priority failed: %s. The next apply retries setting the priority.", instance.ID, err))
	case actual != requested:
		diags.AddWarning("Workflow priority clamped by the server", clampErrorDetail(requested, actual))
	}
	return diags
}

// Mutates plan.Priority to what the server holds; the caller commits state once.
func (r *workflowResource) resolvePlanPriorityOnUpdate(plan *workflowModel, instance *api_client.Workflow) diag.Diagnostics {
	var diags diag.Diagnostics
	if plan.Priority.IsNull() || plan.Priority.IsUnknown() {
		return diags
	}
	requested := plan.Priority.ValueInt64()
	if instance.Priority != nil && *instance.Priority == requested {
		return diags
	}
	actual, err := r.applyPriority(plan.ID.ValueString(), requested)
	if err != nil {
		plan.Priority = types.Int64PointerValue(instance.Priority)
		diags.AddError("Error setting workflow priority", fmt.Sprintf("Could not set priority for workflow %s: %s", plan.ID.ValueString(), err))
		return diags
	}
	if actual != requested {
		plan.Priority = types.Int64Value(actual)
		diags.AddError("Workflow priority out of range", clampErrorDetail(requested, actual))
	}
	return diags
}
