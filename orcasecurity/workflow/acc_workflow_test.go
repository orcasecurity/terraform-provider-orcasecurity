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

const accDefaultSteps = `
    { id = "dismiss", next = "pause", change_state_action = { alert_dismissal_details = { reason = "tf acceptance test" } } },
    { id = "pause", next = "end", wait = { seconds = %d } },
    { id = "end", end = {} },`

func accWorkflowWithSteps(name, extra, start, steps string) string {
	return orcasecurity.TestProviderConfig + fmt.Sprintf(`
resource "orcasecurity_workflow" "test" {
  name    = %q
  %s
  trigger = { sonar_query = %s }
  start   = %q
  steps   = [%s
  ]
}
`, name, extra, accStatusQuery, start, steps)
}

func accWorkflow(name, description string, waitSeconds int, extra string) string {
	return accWorkflowWithSteps(name, fmt.Sprintf("description = %q\n  %s", description, extra), "dismiss", fmt.Sprintf(accDefaultSteps, waitSeconds))
}

func accBranchingWorkflow(name string) string {
	return accWorkflowWithSteps(name, "", "dismiss", `
    { id = "dismiss", next = "branch", change_state_action = { alert_dismissal_details = { reason = "tf acceptance test" } } },
    { id = "branch", condition = { case = { query = `+accStatusQuery+`, next = "pause" }, default = "end" } },
    { id = "pause", next = "end", wait = { seconds = 0 } },
    { id = "end", end = {} },`)
}

func accCase(t *testing.T, steps ...resource.TestStep) {
	t.Helper()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { orcasecurity.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

func checkLiveWorkflow(client *api_client.APIClient, verify func(w *api_client.Workflow) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources["orcasecurity_workflow.test"]
		if !ok {
			return fmt.Errorf("workflow not in state")
		}
		w, err := client.GetWorkflow(rs.Primary.ID)
		if err != nil || w == nil {
			return fmt.Errorf("could not read workflow %s: %v", rs.Primary.ID, err)
		}
		return verify(w)
	}
}

func checkLiveVersion(client *api_client.APIClient, want int64) resource.TestCheckFunc {
	return checkLiveWorkflow(client, func(w *api_client.Workflow) error {
		if w.Version == nil || *w.Version != want {
			return fmt.Errorf("workflow %s is at version %v, want %d", w.ID, w.Version, want)
		}
		return nil
	})
}

func checkLivePriority(client *api_client.APIClient, want int64) resource.TestCheckFunc {
	return checkLiveWorkflow(client, func(w *api_client.Workflow) error {
		if w.Priority == nil || *w.Priority != want {
			return fmt.Errorf("workflow %s is at priority %v, want %d", w.ID, w.Priority, want)
		}
		return nil
	})
}

func TestAccWorkflow_Lifecycle(t *testing.T) {
	client := acctest.APIClient(t)
	name := accName()
	const address = "orcasecurity_workflow.test"

	accCase(t,
		resource.TestStep{
			Config: accWorkflow(name, "first", 0, ""),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(address, "name", name),
				resource.TestCheckResourceAttr(address, "version", "1"),
				resource.TestCheckResourceAttrSet(address, "id"),
				checkLiveVersion(client, 1),
			),
		},
		resource.TestStep{
			Config: accWorkflow(name, "second", 0, ""),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(address, "description", "second"),
				resource.TestCheckResourceAttr(address, "version", "1"),
				checkLiveVersion(client, 1),
			),
		},
		resource.TestStep{
			Config: accWorkflow(name, "second", 60, ""),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(address, "version", "2"),
				checkLiveVersion(client, 2),
			),
		},
		resource.TestStep{
			Config: accWorkflow(name, "second", 60, `status = "disabled"`),
			Check:  resource.TestCheckResourceAttr(address, "status", "disabled"),
		},
		resource.TestStep{
			ResourceName:            address,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: []string{"apply_on_existing"},
		},
	)
}

func TestAccWorkflow_Branching(t *testing.T) {
	acctest.APIClient(t)
	const address = "orcasecurity_workflow.test"
	accCase(t, resource.TestStep{
		Config: accBranchingWorkflow(accName()),
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(address, "steps.1.condition.case.next", "pause"),
			resource.TestCheckResourceAttr(address, "steps.1.condition.default", "end"),
		),
	})
}

func TestAccWorkflow_Priority(t *testing.T) {
	client := acctest.APIClient(t)
	name := accName()
	accCase(t, resource.TestStep{
		Config: accWorkflow(name, "priority", 0, "priority = 1"),
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("orcasecurity_workflow.test", "priority", "1"),
			checkLivePriority(client, 1),
		),
	})
}

func TestAccWorkflow_InvalidGraphFailsAtPlan(t *testing.T) {
	acctest.APIClient(t)
	accCase(t, resource.TestStep{
		Config:      accWorkflowWithSteps(accName(), "", "nowhere", fmt.Sprintf(accDefaultSteps, 0)),
		PlanOnly:    true,
		ExpectError: regexp.MustCompile(`start references unknown step id`),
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
