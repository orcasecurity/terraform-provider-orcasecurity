package workflow_test

import (
	"regexp"
	"testing"

	"terraform-provider-orcasecurity/orcasecurity"
	"terraform-provider-orcasecurity/orcasecurity/internal/testutils"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func seedWorkflows(t *testing.T) *testutils.WorkflowStub {
	stub := testutils.StartWorkflowStub(t)
	stub.Create("alpha", testutils.SampleSteps(), "notify")
	stub.Create("alpha two", testutils.SampleSteps(), "notify")
	stub.Create("beta", []any{map[string]any{"id": "end", "action": map[string]any{"type": "end"}}}, "end")
	stub.Mutate("beta", func(w map[string]any) {
		w["is_global"] = false
		w["business_units"] = []any{"bu-1"}
	})
	return stub
}

func TestWorkflowDataSourceLooksUpByIDAndName(t *testing.T) {
	seedWorkflows(t)
	const byName = `data "orcasecurity_workflow" "t" { name = "alpha" }`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: orcasecurity.TestProviderConfig + "\n" + byName,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.orcasecurity_workflow.t", "id", "00000000-0000-4000-8000-000000000001"),
					resource.TestCheckResourceAttr("data.orcasecurity_workflow.t", "version", "1"),
					resource.TestCheckResourceAttr("data.orcasecurity_workflow.t", "start", "notify"),
					resource.TestCheckResourceAttr("data.orcasecurity_workflow.t", "steps.0.integration_action.slack_template.external_config_id", "cfg-slack"),
					resource.TestCheckResourceAttr("data.orcasecurity_workflow.t", "steps.1.end.%", "0"),
					resource.TestCheckResourceAttr("data.orcasecurity_workflow.t", "priority", "1"),
				),
			},
			{
				Config: orcasecurity.TestProviderConfig + `
data "orcasecurity_workflow" "t" { id = "00000000-0000-4000-8000-000000000002" }`,
				Check: resource.TestCheckResourceAttr("data.orcasecurity_workflow.t", "name", "alpha two"),
			},
			{
				Config: orcasecurity.TestProviderConfig + `
data "orcasecurity_workflow" "t" { name = "missing" }`,
				ExpectError: regexp.MustCompile(`no workflow named "missing"`),
			},
			{
				Config: orcasecurity.TestProviderConfig + `
data "orcasecurity_workflow" "t" { id = "00000000-0000-4000-8000-0000000000ff" }`,
				ExpectError: regexp.MustCompile(`not found`),
			},
		},
	})
}

func TestWorkflowDataSourceRejectsAmbiguousName(t *testing.T) {
	stub := seedWorkflows(t)
	stub.Create("alpha", testutils.SampleSteps(), "notify")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: orcasecurity.TestProviderConfig + `
data "orcasecurity_workflow" "t" { name = "alpha" }`,
			ExpectError: regexp.MustCompile(`2 workflows`),
		}},
	})
}

func TestWorkflowsDataSourceListsAndFilters(t *testing.T) {
	stub := seedWorkflows(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: orcasecurity.TestProviderConfig + `
data "orcasecurity_workflows" "t" {}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.orcasecurity_workflows.t", "workflows.#", "3"),
					resource.TestCheckResourceAttr("data.orcasecurity_workflows.t", "workflows.0.name", "alpha"),
					resource.TestCheckResourceAttr("data.orcasecurity_workflows.t", "workflows.0.priority", "1"),
					resource.TestCheckResourceAttr("data.orcasecurity_workflows.t", "workflows.0.is_global", "true"),
					resource.TestCheckResourceAttr("data.orcasecurity_workflows.t", "workflows.2.business_units.#", "1"),
				),
			},
			{
				Config: orcasecurity.TestProviderConfig + `
data "orcasecurity_workflows" "t" { search = "alpha" }`,
				Check: resource.TestCheckResourceAttr("data.orcasecurity_workflows.t", "workflows.#", "2"),
			},
			{
				Config: orcasecurity.TestProviderConfig + `
data "orcasecurity_workflows" "t" { actions = [2, 10] }`,
				Check: resource.TestCheckResourceAttr("data.orcasecurity_workflows.t", "workflows.#", "2"),
			},
			{
				Config: orcasecurity.TestProviderConfig + `
data "orcasecurity_workflows" "t" { business_unit = "bu-2" }`,
				Check: resource.TestCheckResourceAttr("data.orcasecurity_workflows.t", "workflows.#", "2"),
			},
		},
	})
	var actionQueries int
	for _, r := range stub.Requests {
		if r.Method == "GET" && r.Query != "" && regexp.MustCompile(`actions=2&actions=10`).MatchString(r.Query) {
			actionQueries++
		}
	}
	if actionQueries == 0 {
		t.Error("actions must be sent as a repeated query key")
	}
}

func TestWorkflowDataSourceNeedsIDOrName(t *testing.T) {
	seedWorkflows(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      orcasecurity.TestProviderConfig + "\ndata \"orcasecurity_workflow\" \"t\" {}\n",
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`one \(and only one\)`),
		}},
	})
}
