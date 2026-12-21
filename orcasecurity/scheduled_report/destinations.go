package scheduled_report

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"terraform-provider-orcasecurity/orcasecurity/api_client"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.ResourceWithValidateConfig = &scheduledReportResource{}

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

func destinationIDAttribute(nameKey, service string, example string) schema.StringAttribute {
	return schema.StringAttribute{
		Description: fmt.Sprintf("ID of the connected %s integration template to deliver to. "+
			"Use it instead of `%s` to keep the destination stable when the template is renamed in Orca. "+
			"When set, the ID wins over `%s`: the name is not sent and its value is ignored, so it can be left out. "+
			"Requires the matching `share_to_*` attribute to be `true`. %s "+
			"Not every organization supports destinations by ID; where unsupported, applying fails with an error and `%s` must be used instead.",
			service, nameKey, nameKey, example, nameKey),
		Optional: true,
		Validators: []validator.String{
			stringvalidator.RegexMatches(uuidRegex, "must be a UUID"),
		},
	}
}

func destinationIDAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"bucket_id": destinationIDAttribute("bucket", "S3 bucket",
			"The ID is the `id` attribute of the `orcasecurity_integration_s3_bucket` resource."),
		"azure_blob_container_id": destinationIDAttribute("azure_blob_container", "Azure Blob Storage",
			"No resource or data source of this provider exposes the ID; copy it from the integration in Orca."),
		"google_cloud_storage_template_id": destinationIDAttribute("google_cloud_storage_template", "Google Cloud Storage",
			"No resource or data source of this provider exposes the ID; copy it from the integration in Orca."),
		"snowflake_template_id": destinationIDAttribute("snowflake_template", "Snowflake",
			"No resource or data source of this provider exposes the ID; copy it from the integration in Orca."),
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

// An id-managed destination keeps the name already in state: the server's current template name
// would otherwise show as a diff against a config that leaves the name out, or after a rename.
func (m *scheduledReportResourceModel) applyDestinationConfigs(instance *api_client.ScheduledReport, priorNames []types.String) {
	for i, d := range m.destinations() {
		id := instance.DestinationConfigID(d.service)
		if id == "" {
			*d.id = types.StringNull()
			continue
		}
		*d.id = types.StringValue(id)
		*d.name = priorNames[i]
	}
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
