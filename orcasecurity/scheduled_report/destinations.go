package scheduled_report

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"terraform-provider-orcasecurity/orcasecurity/api_client"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.ResourceWithValidateConfig = &scheduledReportResource{}

const (
	idNotExposed     = "No resource or data source of this provider exposes the ID; copy it from the integration in Orca."
	readErrorSummary = "Error reading scheduled report"
)

var uuidRegex = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type destination struct {
	service  string
	share    *types.Bool
	name     *types.String
	id       *types.String
	nameKey  string
	idKey    string
	shareKey string
}

func (m *scheduledReportResourceModel) destinations() []destination {
	return []destination{
		{api_client.S3BucketServiceName, &m.ShareToBucket, &m.Bucket, &m.BucketID, "bucket", "bucket_id", "share_to_bucket"},
		{api_client.AzureBlobServiceName, &m.ShareToAzureBlob, &m.AzureBlobContainer, &m.AzureBlobContainerID, "azure_blob_container", "azure_blob_container_id", "share_to_azure_blob"},
		{api_client.GoogleCloudStorageServiceName, &m.ShareToGoogleCloudStorage, &m.GoogleCloudStorageTemplate, &m.GoogleCloudStorageTemplateID, "google_cloud_storage_template", "google_cloud_storage_template_id", "share_to_google_cloud_storage"},
		{api_client.SnowflakeServiceName, &m.ShareToSnowflake, &m.SnowflakeTemplate, &m.SnowflakeTemplateID, "snowflake_template", "snowflake_template_id", "share_to_snowflake"},
	}
}

func destinationIDAttribute(nameKey, shareKey, service string, example string) schema.StringAttribute {
	return schema.StringAttribute{
		Description: fmt.Sprintf("ID of the connected %s integration template to deliver to. "+
			"Use it instead of `%s` to keep the destination stable when the template is renamed in Orca. "+
			"When set, the ID wins over `%s`: the name is not sent and its value is ignored, so it can be left out. "+
			"Requires the matching `share_to_*` attribute to be `true`. %s "+
			"Deleting this line does not unlink the destination; set `%s` to `false` to stop delivering to it. "+
			"Also filled in from the report when it is already linked to an integration. "+
			"Not every organization supports destinations by ID; where unsupported, applying fails with an error and `%s` must be used instead.",
			service, nameKey, nameKey, example, shareKey, nameKey),
		Optional: true,
		Computed: true,
		PlanModifiers: []planmodifier.String{
			stringplanmodifier.UseStateForUnknown(),
			refreshWhenDestinationChanges{shareKey: shareKey, nameKey: nameKey},
		},
		Validators: []validator.String{
			stringvalidator.RegexMatches(uuidRegex, "must be a UUID"),
		},
	}
}

func destinationIDAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"bucket_id": destinationIDAttribute("bucket", "share_to_bucket", "S3 bucket",
			"The ID is the `id` attribute of the `orcasecurity_integration_s3_bucket` resource."),
		"azure_blob_container_id": destinationIDAttribute("azure_blob_container", "share_to_azure_blob", "Azure Blob Storage",
			idNotExposed),
		"google_cloud_storage_template_id": destinationIDAttribute("google_cloud_storage_template", "share_to_google_cloud_storage", "Google Cloud Storage",
			idNotExposed),
		"snowflake_template_id": destinationIDAttribute("snowflake_template", "share_to_snowflake", "Snowflake",
			idNotExposed),
	}
}

func (r *scheduledReportResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config scheduledReportResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	for _, d := range config.destinations() {
		if d.id.IsNull() || d.id.IsUnknown() || d.share.IsNull() || d.share.IsUnknown() || d.share.ValueBool() {
			continue
		}
		resp.Diagnostics.AddAttributeError(path.Root(d.idKey), "Destination ID without sharing",
			fmt.Sprintf("%s is set but %s is false; set %s to true or remove %s.", d.idKey, d.shareKey, d.shareKey, d.idKey))
	}
}

func (m *scheduledReportResourceModel) destinationNames() []types.String {
	names := []types.String{}
	for _, d := range m.destinations() {
		names = append(names, *d.name)
	}
	return names
}

func (m *scheduledReportResourceModel) applyDestinationConfigs(instance *api_client.ScheduledReport, priorNames []types.String, managed map[string]bool) {
	for i, d := range m.destinations() {
		id := instance.DestinationConfigID(d.service)
		if id == "" {
			*d.id = types.StringNull()
			continue
		}
		*d.id = types.StringValue(id)
		if managed[d.idKey] {
			*d.name = priorNames[i]
		}
	}
}

const managedPrivateKey = "id_managed"

type privateState interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

func loadManagedDestinations(ctx context.Context, p privateState, diags *diag.Diagnostics) map[string]bool {
	managed := map[string]bool{}
	raw, d := p.GetKey(ctx, managedPrivateKey)
	diags.Append(d...)
	if len(raw) > 0 {
		var keys []string
		if err := json.Unmarshal(raw, &keys); err == nil {
			for _, k := range keys {
				managed[k] = true
			}
		}
	}
	return managed
}

func storeManagedDestinations(ctx context.Context, p privateState, managed map[string]bool, diags *diag.Diagnostics) {
	keys := []string{}
	for _, d := range (&scheduledReportResourceModel{}).destinations() {
		if managed[d.idKey] {
			keys = append(keys, d.idKey)
		}
	}
	raw, _ := json.Marshal(keys)
	diags.Append(p.SetKey(ctx, managedPrivateKey, raw)...)
}

func nextManagedDestinations(config, plan *scheduledReportResourceModel, prior map[string]bool) map[string]bool {
	managed := map[string]bool{}
	planned := plan.destinations()
	for i, d := range config.destinations() {
		keepsShare := !planned[i].share.IsNull() && planned[i].share.ValueBool()
		managed[d.idKey] = !d.id.IsNull() || (prior[d.idKey] && keepsShare)
	}
	return managed
}

func missingDestinationIDs(plan *scheduledReportResourceModel, instance *api_client.ScheduledReport) []string {
	requested := map[string]string{}
	for _, d := range plan.destinations() {
		if !d.id.IsNull() && !d.id.IsUnknown() {
			requested[d.id.ValueString()] = d.idKey
		}
	}
	ids := make([]string, 0, len(requested))
	for id := range requested {
		ids = append(ids, id)
	}
	missing := []string{}
	for _, id := range api_client.MissingConfigIDs(ids, instance.ExternalServiceConfigs) {
		missing = append(missing, fmt.Sprintf("%s (%s)", requested[id], id))
	}
	return missing
}

func (r *scheduledReportResource) verifyDestinationsLinked(plan *scheduledReportResourceModel, instance *api_client.ScheduledReport, diags *diag.Diagnostics) {
	missing := missingDestinationIDs(plan, instance)
	if len(missing) == 0 {
		return
	}
	diags.AddError("Destination was not linked",
		"The report was saved, but the API did not link: "+strings.Join(missing, ", ")+". "+
			"Destinations by ID are not supported for this organization. Use the template name attributes "+
			"(bucket, azure_blob_container, google_cloud_storage_template, snowflake_template) instead of the *_id attributes.")
}

type refreshWhenDestinationChanges struct{ shareKey, nameKey string }

func (refreshWhenDestinationChanges) Description(context.Context) string {
	return "The ID is re-read from the API when the destination is switched off or its name changes."
}

func (m refreshWhenDestinationChanges) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m refreshWhenDestinationChanges) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() || req.State.Raw.IsNull() {
		return
	}
	var share types.Bool
	var plannedName, stateName types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(m.shareKey), &share)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(m.nameKey), &plannedName)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(m.nameKey), &stateName)...)
	switched := !share.IsNull() && !share.IsUnknown() && !share.ValueBool()
	renamed := !plannedName.IsUnknown() && !plannedName.Equal(stateName)
	if (switched || renamed) && !req.StateValue.IsNull() {
		resp.PlanValue = types.StringUnknown()
	}
}

func (m *scheduledReportResourceModel) clearConfigOnlyIDs(config *scheduledReportResourceModel) {
	configured := config.destinations()
	for i, d := range m.destinations() {
		if configured[i].id.IsNull() {
			*d.id = types.StringNull()
		}
	}
}

func (r *scheduledReportResource) fillUnknownDestinationIDs(m *scheduledReportResourceModel, instance *api_client.ScheduledReport, diags *diag.Diagnostics) {
	unknown := false
	for _, d := range m.destinations() {
		unknown = unknown || d.id.IsUnknown()
	}
	if !unknown {
		return
	}
	if len(instance.ExternalServiceConfigs) > 0 {
		services, err := r.apiClient.ListExternalServiceConfigServices()
		if err != nil {
			diags.AddError(readErrorSummary, err.Error())
			return
		}
		instance.AssignDestinationConfigs(services)
	}
	for _, d := range m.destinations() {
		if d.id.IsUnknown() {
			if id := instance.DestinationConfigID(d.service); id != "" {
				*d.id = types.StringValue(id)
			} else {
				*d.id = types.StringNull()
			}
		}
	}
}
