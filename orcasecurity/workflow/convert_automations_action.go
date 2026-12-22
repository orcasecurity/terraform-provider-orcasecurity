package workflow

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"terraform-provider-orcasecurity/orcasecurity/api_client"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ action.Action              = &convertAutomationsAction{}
	_ action.ActionWithConfigure = &convertAutomationsAction{}
)

const maxConvertAutomations = 100

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type convertAutomationsAction struct {
	apiClient *api_client.APIClient
}

type convertAutomationsModel struct {
	AutomationIDs types.List `tfsdk:"automation_ids"`
}

func NewConvertAutomationsAction() action.Action {
	return &convertAutomationsAction{}
}

func (a *convertAutomationsAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_convert_automations"
}

func (a *convertAutomationsAction) Configure(_ context.Context, req action.ConfigureRequest, _ *action.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	a.apiClient = req.ProviderData.(*api_client.APIClient)
}

func (a *convertAutomationsAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Converts automations into workflows. Each automation is disabled and replaced by a new workflow with the same trigger, business units and actions. Automations are converted independently; the action fails if any of them could not be converted, and the ones that were converted stay converted. Run it with `terraform apply -invoke=action.orcasecurity_convert_automations.<name>`.",
		Attributes: map[string]schema.Attribute{
			"automation_ids": schema.ListAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: fmt.Sprintf("IDs of the automations to convert, between 1 and %d. Each ID is a UUID, for example the `id` of an `orcasecurity_automation_v2` resource.", maxConvertAutomations),
				Validators: []validator.List{
					listvalidator.SizeBetween(1, maxConvertAutomations),
					listvalidator.UniqueValues(),
					listvalidator.ValueStringsAre(stringvalidator.RegexMatches(uuidPattern, "must be a UUID")),
				},
			},
		},
	}
}

func (a *convertAutomationsAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	var config convertAutomationsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var ids []string
	resp.Diagnostics.Append(config.AutomationIDs.ElementsAs(ctx, &ids, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	result, err := a.apiClient.ConvertAutomationsToWorkflows(ids)
	if err != nil {
		resp.Diagnostics.AddError("Error converting automations", err.Error())
		return
	}
	messages, diags := summarizeConversion(ids, result)
	for _, message := range messages {
		resp.SendProgress(action.InvokeProgressEvent{Message: message})
	}
	resp.Diagnostics.Append(diags...)
}

func summarizeConversion(requested []string, result *api_client.ConvertAutomationsResult) ([]string, diag.Diagnostics) {
	var messages, failures []string
	alreadyConverted := 0
	seen := map[string]bool{}
	for _, item := range result.Converted {
		seen[strings.ToLower(item.AutomationID)] = true
		messages = append(messages, fmt.Sprintf("Converted automation %s to workflow %s (%s)", item.AutomationID, item.Workflow.ID, item.Workflow.Name))
	}
	for _, item := range result.Failed {
		seen[strings.ToLower(item.AutomationID)] = true
		if item.StatusCode == 409 && item.WorkflowID != "" {
			messages = append(messages, fmt.Sprintf("Automation %s is already converted to workflow %s", item.AutomationID, item.WorkflowID))
			alreadyConverted++
			continue
		}
		failures = append(failures, fmt.Sprintf("%s: %s", item.AutomationID, item.Reason()))
	}
	for _, id := range requested {
		if !seen[strings.ToLower(id)] {
			failures = append(failures, fmt.Sprintf("%s: not reported in the response", id))
		}
	}
	for _, failure := range failures {
		messages = append(messages, "Failed to convert automation "+failure)
	}
	if len(failures) == 0 {
		return messages, nil
	}
	var diags diag.Diagnostics
	diags.AddError(
		fmt.Sprintf("%d of %d automations were not converted", len(failures), len(requested)),
		fmt.Sprintf("%d automation(s) were converted and stay converted. Running the action again reports them as already converted.\n\n%s",
			len(result.Converted)+alreadyConverted, strings.Join(failures, "\n")),
	)
	return messages, diags
}
