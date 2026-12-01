package business_unit_group

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"terraform-provider-orcasecurity/orcasecurity/api_client"
	"terraform-provider-orcasecurity/orcasecurity/internal/backoff"
	"terraform-provider-orcasecurity/orcasecurity/internal/createrecovery"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var (
	_ resource.Resource                = &businessUnitGroupResource{}
	_ resource.ResourceWithConfigure   = &businessUnitGroupResource{}
	_ resource.ResourceWithImportState = &businessUnitGroupResource{}
)

type businessUnitGroupResource struct {
	apiClient *api_client.APIClient
}

type businessUnitGroupModel struct {
	ID                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	GlobalFilter          types.Bool   `tfsdk:"global_filter"`
	AttachedBusinessUnits types.Set    `tfsdk:"attached_business_units"`
}

func NewBusinessUnitGroupResource() resource.Resource {
	return &businessUnitGroupResource{}
}

func (r *businessUnitGroupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_business_unit_group"
}

func (r *businessUnitGroupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	r.apiClient = req.ProviderData.(*api_client.APIClient)
}

func (r *businessUnitGroupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Provides a business unit group, which bundles business units. This resource owns the group's membership: a business unit joins or leaves a group only through `attached_business_units`, and editing the member with `orcasecurity_business_unit` keeps its membership.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Business unit group ID.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description: "Business unit group name.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"global_filter": schema.BoolAttribute{
				Description:   "Org-wide when true. Omitted on create defaults to global. Every member must have the same value; a member that does not is rejected.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"attached_business_units": schema.SetAttribute{
				Description:   "IDs of the business units (or nested groups) that belong to the group. The list is replaced as a whole on every change. When omitted, the current members are left as they are.",
				ElementType:   types.StringType,
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
				Validators:    []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
		},
	}
}

func (r *businessUnitGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func membersFromSet(ctx context.Context, set types.Set) ([]string, diag.Diagnostics) {
	members := []string{}
	if set.IsNull() || set.IsUnknown() {
		return members, nil
	}
	diags := set.ElementsAs(ctx, &members, false)
	return members, diags
}

func (r *businessUnitGroupResource) refresh(ctx context.Context, model *businessUnitGroupModel, id string) (found bool, diags diag.Diagnostics) {
	group, err := r.apiClient.GetBusinessUnitGroup(id)
	if err != nil {
		diags.AddError("Error reading business unit group", fmt.Sprintf("Could not read business unit group ID %s: %s", id, err))
		return false, diags
	}
	if group == nil {
		return false, diags
	}
	if group.BUType != api_client.BusinessUnitTypeFilterGroup {
		diags.AddError("Error reading business unit group",
			fmt.Sprintf("Business unit %s is not a business unit group (type %q). Manage it with orcasecurity_business_unit.", id, group.BUType))
		return false, diags
	}
	members, err := r.apiClient.ListBusinessUnitGroupMemberIDs(id)
	if err != nil {
		diags.AddError("Error reading business unit group members", fmt.Sprintf("Could not list members of business unit group %s: %s", id, err))
		return false, diags
	}
	sort.Strings(members)
	set, d := types.SetValueFrom(ctx, types.StringType, members)
	diags.Append(d...)

	model.ID = types.StringValue(id)
	model.Name = types.StringValue(group.Name)
	if group.GlobalFilter != nil {
		model.GlobalFilter = types.BoolValue(*group.GlobalFilter)
	} else {
		model.GlobalFilter = types.BoolNull()
	}
	model.AttachedBusinessUnits = set
	return true, diags
}

func (r *businessUnitGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan businessUnitGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	members, diags := membersFromSet(ctx, plan.AttachedBusinessUnits)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	data := api_client.BusinessUnitGroup{Name: plan.Name.ValueString(), AttachedBusinessUnits: members}
	global := true
	if !plan.GlobalFilter.IsNull() && !plan.GlobalFilter.IsUnknown() {
		global = plan.GlobalFilter.ValueBool()
		data.GlobalFilter = &global
	}
	if !r.preflight("", global, members, false, &resp.Diagnostics) {
		return
	}

	created, err := createrecovery.Run(ctx, r.apiClient.BusinessUnitGroupCreateOp(data), &resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error creating business unit group", "Could not create business unit group (all members must have the same global_filter as the group): "+err.Error())
		return
	}

	found, d := r.refreshCreated(ctx, &plan, created)
	resp.Diagnostics.Append(d...)
	if !found {
		fallbackToCreated(&plan, created)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if !found {
		resp.Diagnostics.AddError("Error reading the created business unit group",
			fmt.Sprintf("Business unit group %s was created but could not be read back. Terraform marked it as tainted and the next apply replaces it. To keep it instead, check it in Orca and run terraform untaint.", created.ID))
	}
}

var readAfterCreateDelays = []time.Duration{0, 500 * time.Millisecond, time.Second, 2 * time.Second}

func (r *businessUnitGroupResource) refreshCreated(ctx context.Context, plan *businessUnitGroupModel, created *api_client.BusinessUnitGroup) (bool, diag.Diagnostics) {
	var found bool
	var diags diag.Diagnostics
	_, _ = backoff.Poll(ctx, readAfterCreateDelays, func() (bool, error) {
		found, diags = r.refresh(ctx, plan, created.ID)
		return found || diags.HasError(), nil
	})
	return found, diags
}

func fallbackToCreated(plan *businessUnitGroupModel, created *api_client.BusinessUnitGroup) {
	plan.ID = types.StringValue(created.ID)
	if plan.GlobalFilter.IsUnknown() {
		plan.GlobalFilter = types.BoolNull()
		if created.GlobalFilter != nil {
			plan.GlobalFilter = types.BoolValue(*created.GlobalFilter)
		}
	}
	if plan.AttachedBusinessUnits.IsUnknown() {
		plan.AttachedBusinessUnits = types.SetValueMust(types.StringType, nil)
	}
}

func (r *businessUnitGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state businessUnitGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, diags := r.refresh(ctx, &state, state.ID.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		tflog.Warn(ctx, fmt.Sprintf("Business unit group %s is missing on the remote side.", state.ID.ValueString()))
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *businessUnitGroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state businessUnitGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()

	currentMembers, diags := membersFromSet(ctx, state.AttachedBusinessUnits)
	resp.Diagnostics.Append(diags...)
	plannedMembers, diags := membersFromSet(ctx, plan.AttachedBusinessUnits)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	step := newGroupUpdate(plan, state, currentMembers, plannedMembers)
	if step.globalFilter != nil && (step.flipped || step.membersChanged) &&
		!r.preflight(id, *step.globalFilter, plannedMembers, step.flipped, &resp.Diagnostics) {
		return
	}
	if err := step.apply(r.apiClient, id); err != nil {
		resp.Diagnostics.AddError("Error updating business unit group", err.Error())
		return
	}

	if _, d := r.refresh(ctx, &plan, id); d.HasError() {
		resp.Diagnostics.Append(d...)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *businessUnitGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state businessUnitGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.apiClient.DeleteBusinessUnit(state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting business unit group", "Could not delete business unit group: "+err.Error())
	}
}

type groupUpdate struct {
	name           string
	globalFilter   *bool
	nameChanged    bool
	flipped        bool
	membersChanged bool
	currentMembers []string
	plannedMembers []string
	priorName      string
	priorGlobal    *bool
}

func (u groupUpdate) apply(client *api_client.APIClient, id string) error {
	detached := u.flipped && len(u.currentMembers) > 0
	if detached {
		if err := client.SetBusinessUnitGroupMembers(id, nil); err != nil {
			return fmt.Errorf("could not detach the current members before changing global_filter: %w", err)
		}
	}
	if err := u.updateAttributes(client, id, detached); err != nil {
		return err
	}
	return u.attachPlannedMembers(client, id)
}

func (u groupUpdate) updateAttributes(client *api_client.APIClient, id string, detached bool) error {
	if !u.nameChanged && !u.flipped {
		return nil
	}
	_, err := client.UpdateBusinessUnitGroup(id, api_client.BusinessUnitGroup{Name: u.name, GlobalFilter: u.globalFilter})
	if err == nil {
		return nil
	}
	if !detached {
		return fmt.Errorf("could not update business unit group: %w", err)
	}
	if restoreErr := client.SetBusinessUnitGroupMembers(id, u.currentMembers); restoreErr != nil {
		return fmt.Errorf("the global_filter change failed (%w) and restoring the members failed (%v). The group's global_filter may already be the new value. These members are detached: %s. Run terraform plan to refresh, then set attached_business_units to members that match the group's current global_filter", err, restoreErr, strings.Join(u.currentMembers, ", "))
	}
	return fmt.Errorf("the global_filter change was rejected and the previous members were restored. If this group is nested, its parent group must have the same global_filter: %w", err)
}

func (u groupUpdate) attachPlannedMembers(client *api_client.APIClient, id string) error {
	if !u.membersChanged && !u.flipped {
		return nil
	}
	if u.flipped && len(u.plannedMembers) == 0 {
		return nil
	}
	err := client.SetBusinessUnitGroupMembers(id, u.plannedMembers)
	if err == nil {
		return nil
	}
	if u.flipped {
		return u.rollback(client, id, err)
	}
	return fmt.Errorf("could not set the members of the group: all members must have the same global_filter as the group (the group's global_filter is now %s): %w", u.globalFilterText(), err)
}

func (u groupUpdate) detachedText() string {
	if len(u.currentMembers) == 0 {
		return "no members were detached"
	}
	return "these members are detached: " + strings.Join(u.currentMembers, ", ")
}

func (u groupUpdate) revertedText() string {
	if u.nameChanged {
		return "name and global_filter"
	}
	return "global_filter"
}

func (u groupUpdate) rollback(client *api_client.APIClient, id string, attachErr error) error {
	revert := api_client.BusinessUnitGroup{GlobalFilter: u.priorGlobal}
	if u.nameChanged {
		revert.Name = u.priorName
	}
	if _, err := client.UpdateBusinessUnitGroup(id, revert); err != nil {
		return fmt.Errorf("the members could not be attached and rolling back failed, so the group still has its new %s (global_filter %s); %s. Run terraform refresh or plan before choosing members: %w", u.revertedText(), u.globalFilterText(), u.detachedText(), errors.Join(attachErr, err))
	}
	if len(u.currentMembers) == 0 {
		return fmt.Errorf("the members could not be attached, so the group was rolled back to its previous %s: %w", u.revertedText(), attachErr)
	}
	skipped, err := u.reattachPrior(client, id)
	if err != nil {
		return fmt.Errorf("the members could not be attached; rolled back the group's previous %s, but %s. Run terraform refresh, then set attached_business_units to members that match the restored global_filter: %w", u.revertedText(), u.detachedText(), errors.Join(attachErr, err))
	}
	if len(skipped) == len(u.currentMembers) {
		return fmt.Errorf("the members could not be attached; the group was rolled back to its previous %s, but no members were re-attached because they moved to another group meanwhile: %s: %w", u.revertedText(), strings.Join(skipped, ", "), attachErr)
	}
	return fmt.Errorf("the members could not be attached, so the group was rolled back to its previous %s and members%s: %w", u.revertedText(), skippedText(skipped), attachErr)
}

func skippedText(skipped []string) string {
	if len(skipped) == 0 {
		return ""
	}
	return " (members that moved to another group meanwhile were left there: " + strings.Join(skipped, ", ") + ")"
}

func (u groupUpdate) reattachPrior(client *api_client.APIClient, id string) (skipped []string, err error) {
	index, err := client.ListBusinessUnitIndex()
	if err != nil {
		return nil, err
	}
	var keep []string
	for _, memberID := range u.currentMembers {
		if parent := index[memberID].ParentGroup; parent != nil && *parent != id {
			skipped = append(skipped, memberID)
			continue
		}
		keep = append(keep, memberID)
	}
	if len(keep) == 0 {
		return skipped, nil
	}
	return skipped, client.SetBusinessUnitGroupMembers(id, keep)
}

func (u groupUpdate) globalFilterText() string {
	if u.globalFilter == nil {
		return "unchanged"
	}
	return fmt.Sprintf("%t", *u.globalFilter)
}

func newGroupUpdate(plan, state businessUnitGroupModel, currentMembers, plannedMembers []string) groupUpdate {
	step := groupUpdate{
		name:           plan.Name.ValueString(),
		nameChanged:    !plan.Name.Equal(state.Name),
		flipped:        !plan.GlobalFilter.IsNull() && !plan.GlobalFilter.IsUnknown() && !plan.GlobalFilter.Equal(state.GlobalFilter),
		membersChanged: !plan.AttachedBusinessUnits.Equal(state.AttachedBusinessUnits),
		priorName:      state.Name.ValueString(),
		currentMembers: currentMembers,
		plannedMembers: plannedMembers,
	}
	if !state.GlobalFilter.IsNull() && !state.GlobalFilter.IsUnknown() {
		prior := state.GlobalFilter.ValueBool()
		step.priorGlobal = &prior
	}
	if !plan.GlobalFilter.IsNull() && !plan.GlobalFilter.IsUnknown() {
		v := plan.GlobalFilter.ValueBool()
		step.globalFilter = &v
	}
	return step
}
