package workflow_test

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"testing"
	"time"

	"terraform-provider-orcasecurity/orcasecurity"
	"terraform-provider-orcasecurity/orcasecurity/api_client"
	"terraform-provider-orcasecurity/orcasecurity/internal/acctest"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const accStatusQuery = `jsonencode({ models = ["Alert"], type = "object_set", with = { key = "Status", type = "str", operator = "in", values = ["open"] } })`

func accName() string {
	return fmt.Sprintf("tf-acc-wasp-2116-%d", time.Now().UnixNano())
}

func accWorkflow(name, description string, waitSeconds int, extra string) string {
	return orcasecurity.TestProviderConfig + fmt.Sprintf(`
resource "orcasecurity_workflow" "test" {
  name        = %q
  description = %q
  %s
  trigger     = { sonar_query = %s }
  start       = "dismiss"
  steps = [
    { id = "dismiss", next = "pause", change_state_action = { alert_dismissal_details = { reason = "tf acceptance test" } } },
    { id = "pause", next = "end", wait = { seconds = %d } },
    { id = "end", end = {} },
  ]
}
`, name, description, extra, accStatusQuery, waitSeconds)
}

func checkLiveVersion(want int64) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources["orcasecurity_workflow.test"]
		if !ok {
			return fmt.Errorf("workflow not in state")
		}
		endpoint, token := os.Getenv("ORCASECURITY_API_ENDPOINT"), os.Getenv("ORCASECURITY_API_TOKEN")
		client, err := api_client.NewAPIClient(&endpoint, &token)
		if err != nil {
			return err
		}
		w, err := client.GetWorkflow(rs.Primary.ID)
		if err != nil || w == nil || w.Version == nil {
			return fmt.Errorf("could not read workflow %s: %v", rs.Primary.ID, err)
		}
		if *w.Version != want {
			return fmt.Errorf("workflow %s is at version %d, want %d", rs.Primary.ID, *w.Version, want)
		}
		return nil
	}
}

func TestAccWorkflow_Lifecycle(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	acctest.APIClient(t)
	name := accName()
	const address = "orcasecurity_workflow.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { orcasecurity.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: accWorkflow(name, "first", 0, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "name", name),
					resource.TestCheckResourceAttr(address, "version", "1"),
					resource.TestCheckResourceAttrSet(address, "id"),
					checkLiveVersion(1),
				),
			},
			{
				Config: accWorkflow(name, "second", 0, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "description", "second"),
					resource.TestCheckResourceAttr(address, "version", "1"),
					checkLiveVersion(1),
				),
			},
			{
				Config: accWorkflow(name, "second", 60, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "version", "2"),
					checkLiveVersion(2),
				),
			},
			{
				Config: accWorkflow(name, "second", 60, `status = "disabled"`),
				Check:  resource.TestCheckResourceAttr(address, "status", "disabled"),
			},
			{
				ResourceName:            address,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"apply_on_existing", "steps.0.change_state_action.alert_dismissal_details.reason"},
			},
		},
	})
}

func TestAccWorkflow_NameClash(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	acctest.APIClient(t)
	name := accName()
	config := accWorkflow(name, "first", 0, "") + `
resource "orcasecurity_workflow" "clash" {
  depends_on = [orcasecurity_workflow.test]
  name       = ` + strconv.Quote(name) + `
  trigger    = { sonar_query = ` + accStatusQuery + ` }
  start      = "end"
  steps      = [{ id = "end", end = {} }]
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { orcasecurity.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps:                    []resource.TestStep{{Config: config, ExpectError: regexp.MustCompile(`already exists`)}},
	})
}

func TestAccWorkflow_DataSources(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	acctest.APIClient(t)
	name := accName()
	config := accWorkflow(name, "data source", 0, "") + `
data "orcasecurity_workflow" "by_name" {
  name = orcasecurity_workflow.test.name
}

data "orcasecurity_workflow" "by_id" {
  id = orcasecurity_workflow.test.id
}

data "orcasecurity_workflows" "found" {
  search     = orcasecurity_workflow.test.name
  depends_on = [orcasecurity_workflow.test]
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { orcasecurity.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: config,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair("data.orcasecurity_workflow.by_name", "id", "orcasecurity_workflow.test", "id"),
				resource.TestCheckResourceAttrPair("data.orcasecurity_workflow.by_id", "version", "orcasecurity_workflow.test", "version"),
				resource.TestCheckResourceAttr("data.orcasecurity_workflow.by_id", "steps.1.wait.seconds", "0"),
				resource.TestCheckResourceAttr("data.orcasecurity_workflows.found", "workflows.#", "1"),
				resource.TestCheckResourceAttrPair("data.orcasecurity_workflows.found", "workflows.0.id", "orcasecurity_workflow.test", "id"),
			),
		}},
	})
}
