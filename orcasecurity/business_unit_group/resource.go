package business_unit_group

import (
	"context"
	"fmt"
	"sort"

	"terraform-provider-orcasecurity/orcasecurity/api_client"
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
	if !plan.GlobalFilter.IsNull() && !plan.GlobalFilter.IsUnknown() {
		v := plan.GlobalFilter.ValueBool()
		data.GlobalFilter = &v
	}

	created, err := createrecovery.Run(ctx, r.apiClient.BusinessUnitGroupCreateOp(data), &resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error creating business unit group", "Could not create business unit group: "+err.Error())
		return
	}

	if _, d := r.refresh(ctx, &plan, created.ID); d.HasError() {
		resp.Diagnostics.Append(d...)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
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

	if !plan.Name.Equal(state.Name) || !plan.GlobalFilter.Equal(state.GlobalFilter) {
		data := api_client.BusinessUnitGroup{Name: plan.Name.ValueString()}
		if !plan.GlobalFilter.IsNull() && !plan.GlobalFilter.IsUnknown() {
			v := plan.GlobalFilter.ValueBool()
			data.GlobalFilter = &v
		}
		if _, err := r.apiClient.UpdateBusinessUnitGroup(id, data); err != nil {
			resp.Diagnostics.AddError("Error updating business unit group", "Could not update business unit group: "+err.Error())
			return
		}
	}

	if !plan.AttachedBusinessUnits.Equal(state.AttachedBusinessUnits) {
		members, diags := membersFromSet(ctx, plan.AttachedBusinessUnits)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		if err := r.apiClient.SetBusinessUnitGroupMembers(id, members); err != nil {
			resp.Diagnostics.AddError("Error updating business unit group members", "Could not update business unit group members: "+err.Error())
			return
		}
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
