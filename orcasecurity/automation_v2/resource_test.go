package automation_v2_test

import (
	"fmt"
	"os"
	"regexp"
	"terraform-provider-orcasecurity/orcasecurity"
	"terraform-provider-orcasecurity/orcasecurity/api_client"
	"terraform-provider-orcasecurity/orcasecurity/internal/acctest"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testAccCheckServerPriority verifies against the live API — not just
// Terraform state — that the automation's server-side priority matches want.
// priority is a plain Optional attribute copied from plan into state, so a
// state-only check would pass even if the priority PUT was never issued.
func testAccCheckServerPriority(resourceName string, want int64) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource %s not found in state", resourceName)
		}
		endpoint := os.Getenv("ORCASECURITY_API_ENDPOINT")
		token := os.Getenv("ORCASECURITY_API_TOKEN")
		client, err := api_client.NewAPIClient(&endpoint, &token)
		if err != nil {
			return err
		}
		instance, err := client.GetAutomationV2(rs.Primary.ID)
		if err != nil {
			return err
		}
		if instance == nil {
			return fmt.Errorf("automation %s not found via API", rs.Primary.ID)
		}
		if instance.Priority == nil {
			return fmt.Errorf("automation %s has no priority on the server", rs.Primary.ID)
		}
		if *instance.Priority != want {
			return fmt.Errorf("automation %s has server priority %d, want %d", rs.Primary.ID, *instance.Priority, want)
		}
		return nil
	}
}

// requireIntegrationConfigID returns a real integration config UUID from the
// given env var, or skips the test when it is unset. Automation actions that
// reference an external integration (Jira, Slack, Datadog, ...) need a config
// UUID that actually exists in the target org; placeholder UUIDs are rejected
// by the API with a 400. These tests are therefore opt-in: set the env var to a
// valid config UUID (as the UI would use) to run them live.
func requireIntegrationConfigID(t *testing.T, envVar string) string {
	t.Helper()
	v := os.Getenv(envVar)
	if v == "" {
		t.Skipf("set %s to a valid integration config UUID in the target org to run this test", envVar)
	}
	return v
}

func TestAccAutomationV2Resource_RequireAtLeastOneAction(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Test that at least one action is required
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name = "test name v2"
  description = "test description v2"
  status = "enabled"
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type = "object_set"
    })
  }
}
`,
				ExpectError: regexp.MustCompile("At least one of these attributes must be configured"),
			},
		},
	})
}

func TestAccAutomationV2Resource_RequireFilter(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Test that filter is required
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name = "test name v2"
  description = "test description v2"
  status = "enabled"
  sumo_logic_template = {
    external_config_id = "test-uuid"
  }
}
`,
				ExpectError: regexp.MustCompile(`Missing required argument`),
			},
		},
	})
}

// Test resource with Jira Cloud integration using external_config_id
func TestAccAutomationV2Resource_JiraCloud(t *testing.T) {
	configID := requireIntegrationConfigID(t, "ORCASECURITY_ACC_JIRA_CLOUD_CONFIG_ID")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name = "test name v2"
  description = "test description v2"
  status = "enabled"
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type = "object_set"
    })
  }
  jira_cloud_template = {
    external_config_id = "` + configID + `"
    parent_issue = "FOO-1"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "name", "test name v2"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "description", "test description v2"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "status", "enabled"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "jira_cloud_template.external_config_id", configID),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "jira_cloud_template.parent_issue", "FOO-1"),
					// Verify dynamic values have any value set in the state
					resource.TestCheckResourceAttrSet("orcasecurity_automation_v2.test", "id"),
					resource.TestCheckResourceAttrSet("orcasecurity_automation_v2.test", "organization_id"),
				),
			},
			// ImportState testing
			{
				ResourceName:      "orcasecurity_automation_v2.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Update and Read testing
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name = "test name v2 updated"
  description = "test description v2 updated"
  status = "enabled"
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type = "object_set"
    })
  }
  jira_cloud_template = {
    external_config_id = "` + configID + `"
    parent_issue = "FOO-2"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "name", "test name v2 updated"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "description", "test description v2 updated"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "status", "enabled"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "jira_cloud_template.external_config_id", configID),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "jira_cloud_template.parent_issue", "FOO-2"),
					resource.TestCheckResourceAttrSet("orcasecurity_automation_v2.test", "id"),
					resource.TestCheckResourceAttrSet("orcasecurity_automation_v2.test", "organization_id"),
				),
			},
		},
	})
}

// Test resource with Sumo Logic integration using external_config_id
func TestAccAutomationV2Resource_SumoLogic(t *testing.T) {
	configID := requireIntegrationConfigID(t, "ORCASECURITY_ACC_SUMO_LOGIC_CONFIG_ID")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name = "test sumo logic automation"
  description = "test sumo logic description"
  status = "enabled"
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type = "object_set"
    })
  }
  sumo_logic_template = {
    external_config_id = "` + configID + `"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "name", "test sumo logic automation"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "sumo_logic_template.external_config_id", configID),
				),
			},
		},
	})
}

// Test resource with Azure Sentinel integration using external_config_id
func TestAccAutomationV2Resource_AzureSentinel(t *testing.T) {
	configID := requireIntegrationConfigID(t, "ORCASECURITY_ACC_AZURE_SENTINEL_CONFIG_ID")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name = "test azure sentinel automation"
  description = "test azure sentinel description"
  status = "enabled"
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type = "object_set"
    })
  }
  azure_sentinel_template = {
    external_config_id = "` + configID + `"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "name", "test azure sentinel automation"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "azure_sentinel_template.external_config_id", configID),
				),
			},
		},
	})
}

// Test resource with Slack integration using external_config_id
func TestAccAutomationV2Resource_Slack(t *testing.T) {
	configID := requireIntegrationConfigID(t, "ORCASECURITY_ACC_SLACK_CONFIG_ID")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name = "test slack automation"
  description = "test slack description"
  status = "enabled"
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type = "object_set"
    })
  }
  slack_template = {
    external_config_id = "` + configID + `"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "name", "test slack automation"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "slack_template.external_config_id", configID),
				),
			},
		},
	})
}

// Test resource with Datadog integration including type field
func TestAccAutomationV2Resource_Datadog(t *testing.T) {
	configID := requireIntegrationConfigID(t, "ORCASECURITY_ACC_DATADOG_CONFIG_ID")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read testing with LOGS type
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name = "test datadog automation"
  description = "test datadog description"
  status = "enabled"
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type = "object_set"
    })
  }
  datadog_template = {
    external_config_id = "` + configID + `"
    type = "LOGS"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "name", "test datadog automation"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "datadog_template.external_config_id", configID),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "datadog_template.type", "LOGS"),
				),
			},
			// Update to EVENT type
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name = "test datadog automation updated"
  description = "test datadog description updated"
  status = "enabled"
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type = "object_set"
    })
  }
  datadog_template = {
    external_config_id = "` + configID + `"
    type = "EVENT"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "name", "test datadog automation updated"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "datadog_template.external_config_id", configID),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "datadog_template.type", "EVENT"),
				),
			},
		},
	})
}

// Test resource with invalid Datadog type
func TestAccAutomationV2Resource_DatadogInvalidType(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name = "test datadog automation"
  description = "test datadog description"
  status = "enabled"
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type = "object_set"
    })
  }
  datadog_template = {
    external_config_id = "test-datadog-config-uuid"
    type = "INVALID"
  }
}
`,
				ExpectError: regexp.MustCompile("value must be one of.*LOGS.*EVENT"),
			},
		},
	})
}

// Test resource with webhook integration using external_config_id.
//
// The backend requires external_config_id to reference a real, enabled
// integration config in the org (AutomationSerializer.validate_external_config),
// so the test provisions its own webhook template with a dummy URL — webhook
// config validation is schema-only, no live external call, no real credentials.
// The automation references the template's id, which makes Terraform create the
// webhook first and tear both down when the test finishes.
//
// Other integrations (slack, jira_cloud, azure_sentinel, sumo_logic, datadog)
// need real external credentials or have no creatable provider resource, so
// their tests are opt-in via ORCASECURITY_ACC_*_CONFIG_ID env vars.
func TestAccAutomationV2Resource_Webhook(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { orcasecurity.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_integration_webhook_template" "test_webhook" {
  template_name = "tf-acc-webhook-for-automation"
  is_enabled    = true

  config = {
    webhook_url = "https://example.com/orca-tf-acc-test"
    type        = "common"
  }
}

resource "orcasecurity_automation_v2" "test" {
  name = "test webhook automation"
  description = "test webhook description"
  status = "enabled"
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type = "object_set"
    })
  }
  webhook_template = {
    external_config_id = orcasecurity_integration_webhook_template.test_webhook.id
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "name", "test webhook automation"),
					resource.TestCheckResourceAttrPair(
						"orcasecurity_automation_v2.test", "webhook_template.external_config_id",
						"orcasecurity_integration_webhook_template.test_webhook", "id",
					),
				),
			},
		},
	})
}

// Test resource with email template
func TestAccAutomationV2Resource_Email(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name = "test email automation"
  description = "test email description"
  status = "enabled"
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type = "object_set"
    })
  }
  email_template = {
    email = ["test@example.com", "admin@example.com"]
    multi_alerts = true
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "name", "test email automation"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "email_template.email.0", "test@example.com"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "email_template.email.1", "admin@example.com"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "email_template.multi_alerts", "true"),
				),
			},
		},
	})
}

// Test resource with snooze template
func TestAccAutomationV2Resource_Snooze(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name = "test snooze automation"
  description = "test snooze description"
  status = "enabled"
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type = "object_set"
    })
  }
  snooze_template = {
    days = 7
    reason = "Under investigation"
    justification = "Security team is currently investigating this issue"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "name", "test snooze automation"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "snooze_template.days", "7"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "snooze_template.reason", "Under investigation"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "snooze_template.justification", "Security team is currently investigating this issue"),
				),
			},
		},
	})
}

// Test resource with invalid JSON in sonar_query
func TestAccAutomationV2Resource_InvalidJSON(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name = "test invalid json"
  description = "test invalid json"
  status = "enabled"
  filter = {
    sonar_query = "invalid json string"
  }
  sumo_logic_template = {
    external_config_id = "test-uuid"
  }
}
`,
				ExpectError: regexp.MustCompile("invalid sonar_query JSON"),
			},
		},
	})
}

// Test resource with priority
func TestAccAutomationV2Resource_Priority(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create with priority = 1
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name = "test automation with priority"
  description = "test automation with priority"
  status = "enabled"
  priority = 1
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type = "object_set"
    })
  }
  alert_dismissal_details = {
    reason = "acceptance test"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "name", "test automation with priority"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "priority", "1"),
					testAccCheckServerPriority("orcasecurity_automation_v2.test", 1),
				),
			},
			// Update priority to 2
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name = "test automation with priority"
  description = "test automation with priority"
  status = "enabled"
  priority = 2
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type = "object_set"
    })
  }
  alert_dismissal_details = {
    reason = "acceptance test"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "name", "test automation with priority"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "priority", "2"),
					testAccCheckServerPriority("orcasecurity_automation_v2.test", 2),
				),
			},
			// Priority-only change with status OMITTED from config. status is
			// Optional+Computed; without UseStateForUnknown the framework would
			// plan it as unknown, modelsEqualIgnoringPriority would see
			// plan.Status unknown vs state.Status concrete, skip the priority-
			// only fast path, and fall into the full CRUD PUT. This step exercises
			// the realistic config (no status) and asserts status is carried from
			// state (still "enabled") with a clean, idempotent apply.
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name = "test automation with priority"
  description = "test automation with priority"
  priority = 3
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type = "object_set"
    })
  }
  alert_dismissal_details = {
    reason = "acceptance test"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "priority", "3"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "status", "enabled"),
					testAccCheckServerPriority("orcasecurity_automation_v2.test", 3),
				),
			},
			// Update a non-priority attribute: exercises the full CRUD update
			// path (not the priority-only fast path) and confirms the tracked
			// priority survives it.
			{
				Config: orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name = "test automation with priority"
  description = "test automation with priority (updated)"
  status = "enabled"
  priority = 2
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type = "object_set"
    })
  }
  alert_dismissal_details = {
    reason = "acceptance test"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "description", "test automation with priority (updated)"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "priority", "2"),
					testAccCheckServerPriority("orcasecurity_automation_v2.test", 2),
				),
			},
		},
	})
}

// Test resource with end_time
func TestAccAutomationV2Resource_WithEndTime(t *testing.T) {
	// The server rejects end_time values in the past, so a hardcoded date
	// would rot; always aim one year ahead.
	endTime := time.Now().UTC().AddDate(1, 0, 0).Truncate(time.Second).Format(time.RFC3339)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: orcasecurity.TestProviderConfig + fmt.Sprintf(`
resource "orcasecurity_automation_v2" "test" {
  name = "test automation with end time"
  description = "test automation with end time"
  status = "enabled"
  end_time = %q
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type = "object_set"
    })
  }
  alert_dismissal_details = {
    reason = "acceptance test"
  }
}
`, endTime),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "name", "test automation with end time"),
					resource.TestCheckResourceAttr("orcasecurity_automation_v2.test", "end_time", endTime),
				),
			},
		},
	})
}

func TestAccAutomationV2Resource_DescriptionOmitted(t *testing.T) {
	const addr = "orcasecurity_automation_v2.test"
	config := orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name   = "tf-acc description omitted"
  status = "enabled"
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type   = "object_set"
    })
  }
  alert_dismissal_details = {
    reason = "acceptance test"
  }
}
`
	setDescriptionInUI := func(want string) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			rs, ok := s.RootModule().Resources[addr]
			if !ok {
				return fmt.Errorf("%s not in state", addr)
			}
			client := acctest.APIClient(t)
			instance, err := client.GetAutomationV2(rs.Primary.ID)
			if err != nil || instance == nil {
				return fmt.Errorf("could not read automation %s: %v", rs.Primary.ID, err)
			}
			instance.Description = &want
			_, err = client.UpdateAutomationV2(rs.Primary.ID, *instance)
			return err
		}
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.TestCheckResourceAttr(addr, "description", ""),
			},
			{Config: config, PlanOnly: true},
			{
				Config:                  config,
				ResourceName:            addr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"apply_on_existing"},
			},
			{
				Config: config,
				Check:  setDescriptionInUI("set outside terraform"),
			},
			{
				Config: config,
				Check:  resource.TestCheckResourceAttr(addr, "description", "set outside terraform"),
			},
			{Config: config, PlanOnly: true},
		},
	})
}
