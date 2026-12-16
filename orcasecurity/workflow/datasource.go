package workflow

import (
	"context"
	"fmt"
	"strings"
	"terraform-provider-orcasecurity/orcasecurity/api_client"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &workflowDataSource{}
	_ datasource.DataSourceWithConfigure = &workflowDataSource{}
)

type workflowDataSource struct {
	apiClient *api_client.APIClient
}

type workflowDataModel struct {
	ID             types.String  `tfsdk:"id"`
	Name           types.String  `tfsdk:"name"`
	Description    types.String  `tfsdk:"description"`
	Status         types.String  `tfsdk:"status"`
	BusinessUnits  types.Set     `tfsdk:"business_units"`
	EndTime        types.String  `tfsdk:"end_time"`
	Priority       types.Int64   `tfsdk:"priority"`
	Version        types.Int64   `tfsdk:"version"`
	OrganizationID types.String  `tfsdk:"organization_id"`
	Trigger        *triggerModel `tfsdk:"trigger"`
	Start          types.String  `tfsdk:"start"`
	SiemToken      types.String  `tfsdk:"siem_token"`
	Steps          []stepModel   `tfsdk:"steps"`
}

func NewWorkflowDataSource() datasource.DataSource {
	return &workflowDataSource{}
}

func (d *workflowDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workflow"
}

func (d *workflowDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	d.apiClient = req.ProviderData.(*api_client.APIClient)
}

func computedAttributes(attrs map[string]schema.Attribute) map[string]dsschema.Attribute {
	out := make(map[string]dsschema.Attribute, len(attrs))
	for name, a := range attrs {
		if name == "apply_on_existing" {
			continue
		}
		out[name] = computedAttribute(a)
	}
	return out
}

func computedAttribute(a schema.Attribute) dsschema.Attribute {
	switch v := a.(type) {
	case schema.StringAttribute:
		return dsschema.StringAttribute{Computed: true, Description: v.Description, CustomType: v.CustomType}
	case schema.Int64Attribute:
		return dsschema.Int64Attribute{Computed: true, Description: v.Description}
	case schema.Float64Attribute:
		return dsschema.Float64Attribute{Computed: true, Description: v.Description}
	case schema.BoolAttribute:
		return dsschema.BoolAttribute{Computed: true, Description: v.Description}
	case schema.ListAttribute:
		return dsschema.ListAttribute{Computed: true, Description: v.Description, ElementType: v.ElementType}
	case schema.SetAttribute:
		return dsschema.SetAttribute{Computed: true, Description: v.Description, ElementType: v.ElementType}
	case schema.SingleNestedAttribute:
		return dsschema.SingleNestedAttribute{Computed: true, Description: v.Description, Attributes: computedAttributes(v.Attributes)}
	case schema.ListNestedAttribute:
		return dsschema.ListNestedAttribute{
			Computed:     true,
			Description:  v.Description,
			NestedObject: dsschema.NestedAttributeObject{Attributes: computedAttributes(v.NestedObject.Attributes)},
		}
	}
	panic(fmt.Sprintf("workflow data source: unsupported attribute type %T", a))
}

var dataSourceDescriptions = map[string]string{
	"description":    "Workflow description. Empty when the workflow has none.",
	"status":         "Workflow status: 'enabled' or 'disabled'.",
	"business_units": "IDs of the business units the workflow applies to. Empty when the workflow is global.",
	"siem_token":     "ID of the API token a SIEM uses to pull the alerts matching the trigger query. Empty when there is none.",
	"end_time":       "End time for the workflow (ISO 8601 format). The workflow stops triggering new runs after this time. Empty when the workflow has no end time.",
}

func (d *workflowDataSource) Schema(ctx context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	var resourceSchema resource.SchemaResponse
	(&workflowResource{}).Schema(ctx, resource.SchemaRequest{}, &resourceSchema)
	attrs := computedAttributes(resourceSchema.Schema.Attributes)
	for name, description := range dataSourceDescriptions {
		switch attr := attrs[name].(type) {
		case dsschema.StringAttribute:
			attr.Description = description
			attrs[name] = attr
		case dsschema.SetAttribute:
			attr.Description = description
			attrs[name] = attr
		}
	}
	attrs["id"] = dsschema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Description: "Workflow ID. Set exactly one of `id` or `name`.",
		Validators:  []validator.String{stringvalidator.ExactlyOneOf(path.MatchRoot("name"))},
	}
	attrs["name"] = dsschema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Description: "Workflow name. Set exactly one of `id` or `name`. The name must match exactly one workflow.",
		Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
	}
	resp.Schema = dsschema.Schema{
		Description: "Looks up a workflow by ID or name. Workflows with step types the provider does not manage cannot be read.",
		Attributes:  attrs,
	}
}

func (d *workflowDataSource) find(config workflowDataModel) (*api_client.Workflow, error) {
	if !config.ID.IsNull() {
		w, err := d.apiClient.GetWorkflow(config.ID.ValueString())
		if err == nil && w == nil {
			err = fmt.Errorf("workflow %s not found", config.ID.ValueString())
		}
		return w, err
	}
	name := strings.TrimSpace(config.Name.ValueString())
	all, err := d.apiClient.ListWorkflows(api_client.WorkflowListFilters{Search: name})
	if err != nil {
		return nil, err
	}
	var matches []api_client.Workflow
	for _, w := range all {
		if strings.TrimSpace(w.Name) == name {
			matches = append(matches, w)
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no workflow named %q exists", name)
	case 1:
		return d.apiClient.GetWorkflow(matches[0].ID)
	}
	return nil, fmt.Errorf("%d workflows are named %q; look it up by id instead", len(matches), name)
}

func (d *workflowDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config workflowDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	instance, err := d.find(config)
	if err == nil && instance == nil {
		err = fmt.Errorf("workflow not found")
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading workflow", err.Error())
		return
	}
	model, diags := modelFromAPI(instance, &workflowModel{Priority: types.Int64PointerValue(instance.Priority)})
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, workflowDataModel{
		ID: model.ID, Name: model.Name, Description: model.Description, Status: model.Status,
		BusinessUnits: model.BusinessUnits, EndTime: model.EndTime, Priority: model.Priority, Version: model.Version,
		OrganizationID: model.OrganizationID, Trigger: model.Trigger, Start: model.Start, SiemToken: model.SiemToken, Steps: model.Steps,
	})...)
}
