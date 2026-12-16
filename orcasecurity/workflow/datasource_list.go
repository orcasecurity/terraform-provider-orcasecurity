package workflow

import (
	"context"
	"terraform-provider-orcasecurity/orcasecurity/api_client"
	"terraform-provider-orcasecurity/orcasecurity/tfconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &workflowsDataSource{}
	_ datasource.DataSourceWithConfigure = &workflowsDataSource{}
)

type workflowsDataSource struct {
	apiClient *api_client.APIClient
}

type workflowsDataModel struct {
	Search       types.String           `tfsdk:"search"`
	BusinessUnit types.String           `tfsdk:"business_unit"`
	Actions      types.List             `tfsdk:"actions"`
	Workflows    []workflowSummaryModel `tfsdk:"workflows"`
}

type workflowSummaryModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Description   types.String `tfsdk:"description"`
	Status        types.String `tfsdk:"status"`
	Priority      types.Int64  `tfsdk:"priority"`
	BusinessUnits types.Set    `tfsdk:"business_units"`
	IsGlobal      types.Bool   `tfsdk:"is_global"`
	Version       types.Int64  `tfsdk:"version"`
	CreatedAt     types.String `tfsdk:"created_at"`
	UpdatedAt     types.String `tfsdk:"updated_at"`
}

func NewWorkflowsDataSource() datasource.DataSource {
	return &workflowsDataSource{}
}

func (d *workflowsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workflows"
}

func (d *workflowsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	d.apiClient = req.ProviderData.(*api_client.APIClient)
}

func (d *workflowsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists workflows in evaluation order (priority ascending).",
		Attributes: map[string]schema.Attribute{
			"search":        schema.StringAttribute{Optional: true, Description: "Only return workflows whose name contains this text."},
			"business_unit": schema.StringAttribute{Optional: true, Description: "Only return workflows that apply to this business unit ID, including global workflows."},
			"actions": schema.ListAttribute{
				Optional:    true,
				ElementType: types.Int64Type,
				Description: "Only return workflows with a step running one of these action type IDs (for example 2 for Slack, 10 for Jira Cloud).",
			},
			"workflows": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The matching workflows.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":             schema.StringAttribute{Computed: true, Description: "Workflow ID."},
					"name":           schema.StringAttribute{Computed: true, Description: "Workflow name."},
					"description":    schema.StringAttribute{Computed: true, Description: "Workflow description."},
					"status":         schema.StringAttribute{Computed: true, Description: "Workflow status: 'enabled' or 'disabled'."},
					"priority":       schema.Int64Attribute{Computed: true, Description: "Evaluation-order priority (1 = evaluated first)."},
					"business_units": schema.SetAttribute{Computed: true, ElementType: types.StringType, Description: "IDs of the business units the workflow applies to."},
					"is_global":      schema.BoolAttribute{Computed: true, Description: "Whether the workflow applies to the whole organization."},
					"version":        schema.Int64Attribute{Computed: true, Description: "Version of the workflow definition."},
					"created_at":     schema.StringAttribute{Computed: true, Description: "Creation time."},
					"updated_at":     schema.StringAttribute{Computed: true, Description: "Last update time."},
				}},
			},
		},
	}
}

func (d *workflowsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config workflowsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	filters := api_client.WorkflowListFilters{Search: config.Search.ValueString(), BusinessUnit: config.BusinessUnit.ValueString()}
	if tfconv.Known(config.Actions) {
		var actions []int64
		resp.Diagnostics.Append(config.Actions.ElementsAs(ctx, &actions, false)...)
		for _, a := range actions {
			filters.Actions = append(filters.Actions, int32(a))
		}
	}
	all, err := d.apiClient.ListWorkflows(filters)
	if err != nil {
		resp.Diagnostics.AddError("Error listing workflows", err.Error())
		return
	}
	config.Workflows = make([]workflowSummaryModel, 0, len(all))
	for _, w := range all {
		config.Workflows = append(config.Workflows, workflowSummaryModel{
			ID: types.StringValue(w.ID), Name: types.StringValue(w.Name), Description: types.StringValue(w.DescriptionText()),
			Status: types.StringValue(normalizeStatus(w.Status)), Priority: types.Int64PointerValue(w.Priority),
			BusinessUnits: businessUnitSet(w.BusinessUnits), IsGlobal: types.BoolValue(w.IsGlobal), Version: types.Int64PointerValue(w.Version),
			CreatedAt: tfconv.StringOrNull(w.CreatedAt), UpdatedAt: tfconv.StringOrNull(w.UpdatedAt),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
