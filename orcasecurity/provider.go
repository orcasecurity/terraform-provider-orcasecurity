package orcasecurity

import (
	"context"
	"fmt"
	"os"
	"strings"
	"terraform-provider-orcasecurity/orcasecurity/add_users"
	"terraform-provider-orcasecurity/orcasecurity/admission_controller"
	"terraform-provider-orcasecurity/orcasecurity/akamai"
	"terraform-provider-orcasecurity/orcasecurity/api_client"
	"terraform-provider-orcasecurity/orcasecurity/automation_v2"
	"terraform-provider-orcasecurity/orcasecurity/automation_v2_priorities"
	"terraform-provider-orcasecurity/orcasecurity/automation_v2_priority_order"
	"terraform-provider-orcasecurity/orcasecurity/azure_devops_template"
	"terraform-provider-orcasecurity/orcasecurity/azure_sentinel"
	"terraform-provider-orcasecurity/orcasecurity/business_unit"
	"terraform-provider-orcasecurity/orcasecurity/business_unit_group"
	"terraform-provider-orcasecurity/orcasecurity/cloudflare"
	"terraform-provider-orcasecurity/orcasecurity/compliance_framework"
	"terraform-provider-orcasecurity/orcasecurity/compliance_framework_selection"
	"terraform-provider-orcasecurity/orcasecurity/crown_jewel"
	"terraform-provider-orcasecurity/orcasecurity/custom_compliance_framework"
	"terraform-provider-orcasecurity/orcasecurity/custom_dashboard"
	"terraform-provider-orcasecurity/orcasecurity/custom_discovery_alert"
	"terraform-provider-orcasecurity/orcasecurity/custom_role"
	"terraform-provider-orcasecurity/orcasecurity/custom_sonar_alert"
	"terraform-provider-orcasecurity/orcasecurity/custom_tag_rule"
	"terraform-provider-orcasecurity/orcasecurity/custom_widget"
	"terraform-provider-orcasecurity/orcasecurity/data_detection_rule"
	"terraform-provider-orcasecurity/orcasecurity/discovery_view"
	"terraform-provider-orcasecurity/orcasecurity/dspm_policy"
	"terraform-provider-orcasecurity/orcasecurity/group"
	"terraform-provider-orcasecurity/orcasecurity/group_access"
	"terraform-provider-orcasecurity/orcasecurity/jira_cloud_resource"
	"terraform-provider-orcasecurity/orcasecurity/jira_cloud_template"
	"terraform-provider-orcasecurity/orcasecurity/jira_template"
	"terraform-provider-orcasecurity/orcasecurity/monday_resource"
	"terraform-provider-orcasecurity/orcasecurity/monday_template"
	"terraform-provider-orcasecurity/orcasecurity/opsgenie"
	"terraform-provider-orcasecurity/orcasecurity/organizations"
	"terraform-provider-orcasecurity/orcasecurity/pagerduty"
	"terraform-provider-orcasecurity/orcasecurity/rbac_role"
	"terraform-provider-orcasecurity/orcasecurity/s3_bucket"
	"terraform-provider-orcasecurity/orcasecurity/scheduled_report"
	"terraform-provider-orcasecurity/orcasecurity/sensitive_data_identifier"
	"terraform-provider-orcasecurity/orcasecurity/servicenow"
	"terraform-provider-orcasecurity/orcasecurity/servicenow_itsm_template"
	"terraform-provider-orcasecurity/orcasecurity/servicenow_sir_template"
	"terraform-provider-orcasecurity/orcasecurity/shift_left_cve_exception_list"
	"terraform-provider-orcasecurity/orcasecurity/shift_left_installation"
	"terraform-provider-orcasecurity/orcasecurity/shift_left_policy"
	"terraform-provider-orcasecurity/orcasecurity/shift_left_policy_catalog_controls"
	"terraform-provider-orcasecurity/orcasecurity/shift_left_project"
	"terraform-provider-orcasecurity/orcasecurity/shift_left_projects"
	"terraform-provider-orcasecurity/orcasecurity/shift_left_repository"
	"terraform-provider-orcasecurity/orcasecurity/shift_left_scm_posture_default_policy"
	"terraform-provider-orcasecurity/orcasecurity/shift_left_unit"
	"terraform-provider-orcasecurity/orcasecurity/slack"
	"terraform-provider-orcasecurity/orcasecurity/snyk"
	"terraform-provider-orcasecurity/orcasecurity/splunk"
	"terraform-provider-orcasecurity/orcasecurity/system_sonar_alert"
	"terraform-provider-orcasecurity/orcasecurity/terraform_cloud"
	"terraform-provider-orcasecurity/orcasecurity/trusted_cloud_account"
	"terraform-provider-orcasecurity/orcasecurity/trusted_dynamic_ip_range"
	"terraform-provider-orcasecurity/orcasecurity/user"
	"terraform-provider-orcasecurity/orcasecurity/user_access"
	"terraform-provider-orcasecurity/orcasecurity/user_preferences"
	"terraform-provider-orcasecurity/orcasecurity/webhook"
	"terraform-provider-orcasecurity/orcasecurity/workflow"
	"terraform-provider-orcasecurity/orcasecurity/zscaler"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure the implementation satisfies the expected interfaces
var (
	_ provider.Provider            = &orcasecurityProvider{}
	_ provider.ProviderWithActions = &orcasecurityProvider{}
)

const apiEndpointEnvName = "ORCASECURITY_API_ENDPOINT"
const apiTokenEnvName = "ORCASECURITY_API_TOKEN"

// New is a helper function to simplify provider server and testing implementation.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &orcasecurityProvider{version: version}
	}
}

// orcasecurityProvider is the provider implementation.
type orcasecurityProvider struct {
	version string
}

type orcasecurityProviderModel struct {
	APIEndpoint types.String `tfsdk:"api_endpoint"`
	APIToken    types.String `tfsdk:"api_token"`
}

// Metadata returns the provider type name.
func (p *orcasecurityProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.Version = p.version
	resp.TypeName = "orcasecurity"
}

// Schema defines the provider-level schema for configuration data.
func (p *orcasecurityProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: fmt.Sprintf(`
This provider is used to interact with the resources supported by Orca Security.
The provider needs to be configured with the proper credentials before it can be used.
Use the navigation to the left to get information about the available resources.  

It is required to configure at least two configuration options: api_endpoint and api_token. 
Both can be configured using environment variables "%s" and "%s" respectively.`, apiEndpointEnvName, apiTokenEnvName),
		Attributes: map[string]schema.Attribute{
			"api_endpoint": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: fmt.Sprintf("API endpoint. Alternatively set `%s` environment variable.  ", apiEndpointEnvName) +
					"No default value provided. The provider will not start if none endpoint provided.",
			},
			"api_token": schema.StringAttribute{
				MarkdownDescription: fmt.Sprintf("API token. Alternatively, set `%s` environment variable.  ", apiTokenEnvName) +
					"Please make sure that API token has enough permissions to access Orca Security resources.",
				Optional:  true,
				Sensitive: true,
			},
		},
	}
}

// Configure prepares a Orca Security API client for data sources and resources.
func (p *orcasecurityProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config orcasecurityProviderModel
	diagnostics := req.Config.Get(ctx, &config)
	resp.Diagnostics.Append(diagnostics...)
	if resp.Diagnostics.HasError() {
		return
	}

	if config.APIEndpoint.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("api_endpoint"),
			"Unknown Orca Security API endpoint",
			fmt.Sprintf("The provider cannot create Orca Security API client as there is an unknown configuration value for the Orca Security API endpoint. "+
				"Either target apply the source of the value first, set the value statically in the configuration, or use the %s environment variable.",
				apiEndpointEnvName,
			),
		)
	}

	if config.APIToken.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("api_token"),
			"Unknown Orca Security API token",
			fmt.Sprintf(
				"The provider cannot create Orca Security API client as there is an unknown configuration value for the Orca Security API token. "+
					"Either target apply the source of the value first, set the value statically in the configuration, or use the %s environment variable.",
				apiTokenEnvName,
			),
		)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	api_endpoint := os.Getenv(apiEndpointEnvName)
	api_token := os.Getenv(apiTokenEnvName)

	if !config.APIEndpoint.IsNull() {
		api_endpoint = config.APIEndpoint.ValueString()
	}
	if !config.APIToken.IsNull() {
		api_token = config.APIToken.ValueString()
	}

	// Trim trailing slashes from the API endpoint
	trimmedEndpoint := strings.TrimRight(api_endpoint, "/")
	if trimmedEndpoint != api_endpoint {
		tflog.Warn(ctx, "Trailing slash detected in 'api_endpoint'. It has been automatically removed.", map[string]interface{}{
			"original": api_endpoint,
			"trimmed":  trimmedEndpoint,
		})
	}

	api_endpoint = trimmedEndpoint

	if api_endpoint == "" {
		resp.Diagnostics.AddAttributeError(
			path.Root("api_endpoint"),
			"Missing Orca Security API endpoint",
			fmt.Sprintf("The provider cannot create Orca Security API client as there is a missing or empty value for the Orca Security API endpoint. "+
				"Set the api_endpoint value in the configuration or use %s environment variable. "+
				"If either is already set, ensure the value is not empty.",
				apiEndpointEnvName,
			),
		)
	}
	if api_token == "" {
		resp.Diagnostics.AddAttributeError(
			path.Root("api_token"),
			"Missing Orca Security API token",
			fmt.Sprintf(
				"The provider cannot create Orca Security API client as there is a missing or empty value for the Orca Security API token. "+
					"Set the api_token value in the configuration or use %s environment variable. "+
					"If either is already set, ensure the value is not empty.",
				apiTokenEnvName,
			),
		)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	client, err := api_client.NewAPIClient(&api_endpoint, &api_token)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to create Orca Security API client",
			"An unexpected error occurred when creating the Orca Security API client. "+
				"If the error is not clear, please contact the provider developers. \n\n"+
				"Orca Security API client error: "+err.Error(),
		)
	}

	resp.ResourceData = client
	resp.DataSourceData = client
	resp.ActionData = client

	tflog.Info(ctx, fmt.Sprintf("Using %s as Orca Security API base URL", api_endpoint))
}

// Actions defines the actions implemented in the provider.
func (p *orcasecurityProvider) Actions(_ context.Context) []func() action.Action {
	return []func() action.Action{
		workflow.NewConvertAutomationsAction,
	}
}

// DataSources defines the data sources implemented in the provider.
func (p *orcasecurityProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		admission_controller.NewAdmissionControllerTemplateDataSource,
		azure_devops_template.NewAzureDevopsTemplateDataSource,
		jira_template.NewJiraTemplateDataSource,
		jira_cloud_resource.NewJiraCloudDataSource,
		monday_resource.NewMondayDataSource,
		s3_bucket.NewS3BucketPolicyDataSource,
		servicenow.NewServiceNowDataSource,
		servicenow.NewServiceNowSchemaDataSource,
		webhook.NewWebhookDataSource,
		organizations.NewOrganizationDataSource,
		user_preferences.NewUserPreferencesDataSource,
		rbac_role.NewRbacRolesDataSource,
		user.NewUsersDataSource,
		sensitive_data_identifier.NewSensitiveDataIdentifiersDataSource,
		shift_left_unit.NewAzureDevopsAccountsDataSource,
		shift_left_unit.NewBitbucketAccountsDataSource,
		shift_left_unit.NewGithubAccountsDataSource,
		shift_left_unit.NewGitlabGroupsDataSource,
		shift_left_installation.NewAzureDevopsInstallationsDataSource,
		shift_left_installation.NewBitbucketInstallationsDataSource,
		shift_left_installation.NewGitlabInstallationsDataSource,
		shift_left_policy_catalog_controls.NewCatalogControlsDataSource,
		shift_left_projects.NewProjectsDataSource,
		shift_left_repository.NewAzureDevopsRepositoriesDataSource,
		shift_left_repository.NewBitbucketRepositoriesDataSource,
		shift_left_repository.NewGithubRepositoriesDataSource,
		shift_left_repository.NewGitlabRepositoriesDataSource,
		automation_v2_priorities.NewAutomationPrioritiesDataSource,
		workflow.NewWorkflowDataSource,
		workflow.NewWorkflowsDataSource,
		crown_jewel.NewCrownJewelDataSource,
		compliance_framework.NewComplianceFrameworksDataSource,
		compliance_framework.NewComplianceFrameworkDataSource,
	}
}

// Resources defines the resources implemented in the provider.
func (p *orcasecurityProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		admission_controller.NewAdmissionControllerControlResource,
		admission_controller.NewAdmissionControllerPolicyResource,
		admission_controller.NewAdmissionControllerPolicyAssignmentResource,
		automation_v2.NewAutomationV2Resource,
		crown_jewel.NewCrownJewelResource,
		compliance_framework_selection.NewComplianceFrameworkSelectionResource,
		custom_compliance_framework.NewCustomComplianceFrameworkResource,
		custom_discovery_alert.NewCustomDiscoveryAlertResource,
		custom_sonar_alert.NewCustomSonarAlertResource,
		custom_tag_rule.NewCustomTagRuleResource,
		custom_role.NewCustomRoleResource,
		group.NewGroupResource,
		group_access.NewGroupAccessResource,
		add_users.NewAddUsersResource,
		user_access.NewUserAccessResource,
		business_unit.NewBusinessUnitResource,
		business_unit_group.NewBusinessUnitGroupResource,
		akamai.NewAkamaiResource,
		azure_sentinel.NewAzureSentinelResource,
		cloudflare.NewCloudflareResource,
		jira_cloud_template.NewJiraCloudTemplateResource,
		monday_template.NewMondayTemplateResource,
		opsgenie.NewOpsgenieResource,
		pagerduty.NewPagerDutyResource,
		s3_bucket.NewS3BucketResource,
		slack.NewSlackResource,
		monday_resource.NewMondayResource,
		snyk.NewSnykResource,
		splunk.NewSplunkResource,
		terraform_cloud.NewTerraformCloudResource,
		webhook.NewWebhookResource,
		zscaler.NewZscalerResource,
		workflow.NewWorkflowResource,
		custom_widget.NewCustomWidgetResource,
		custom_dashboard.NewCustomDashboardResource,
		discovery_view.NewDiscoveryViewResource,
		scheduled_report.NewScheduledReportResource,
		servicenow.NewServiceNowResource,
		servicenow_itsm_template.NewServiceNowITSMTemplateResource,
		servicenow_sir_template.NewServiceNowSIRTemplateResource,
		shift_left_project.NewShiftLeftProjectResource,
		shift_left_policy.NewShiftLeftPolicyResource,
		shift_left_cve_exception_list.NewShiftLeftCveExceptionListResource,
		shift_left_unit.NewAzureDevopsAccountResource,
		shift_left_unit.NewBitbucketAccountResource,
		shift_left_unit.NewGithubAccountResource,
		shift_left_unit.NewGitlabGroupResource,
		shift_left_installation.NewAzureDevopsInstallationResource,
		shift_left_installation.NewBitbucketInstallationResource,
		shift_left_installation.NewGitlabInstallationResource,
		shift_left_repository.NewAzureDevopsRepositoryResource,
		shift_left_repository.NewBitbucketRepositoryResource,
		shift_left_repository.NewGithubRepositoryResource,
		shift_left_repository.NewGitlabRepositoryResource,
		shift_left_scm_posture_default_policy.NewResource,
		system_sonar_alert.NewSystemSonarAlertResource,
		trusted_cloud_account.NewTrustedCloudAccountResource,
		trusted_dynamic_ip_range.NewTrustedDynamicIpRangeResource,
		sensitive_data_identifier.NewSensitiveDataIdentifierResource,
		dspm_policy.NewDspmPolicyResource,
		data_detection_rule.NewDataDetectionRuleResource,
		automation_v2_priority_order.NewAutomationPriorityOrderResource,
	}
}
