package workflow_test

import (
	"fmt"
	"regexp"
	"testing"

	"terraform-provider-orcasecurity/orcasecurity"
	"terraform-provider-orcasecurity/orcasecurity/internal/testutils"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func branchingConfig(steps string) string {
	return orcasecurity.TestProviderConfig + fmt.Sprintf(`
resource "orcasecurity_workflow" "t" {
  name    = "tf-branching"
  start   = "route"
  trigger = { sonar_query = %s }
  steps = [
%s
  ]
}
`, query, steps)
}

const branchingSteps = `
    {
      id = "route"
      switch = {
        cases = [
          { name = "critical", query = ` + query + `, next = "fix" },
          { query = ` + query + `, next = "ask" },
        ]
        default = "end"
      }
    },
    { id = "fix", next = "status", ai_fix_pr_action = {} },
    { id = "status", next = "verify", change_state_action = { change_status_details = { status = "in_progress", reason = "triaged" } } },
    { id = "verify", next = "end", change_state_action = { verify_details = {} } },
    {
      id = "ask"
      llm_condition = {
        prompt = "Is this exploitable?"
        options = [
          { name = "yes", description = "reachable from the internet", next = "fix" },
          { name = "no", next = "end" },
        ]
        default = "end"
      }
    },
    { id = "end", end = {} },
`

func TestWorkflowBranchingStepsApplyWithoutDrift(t *testing.T) {
	stub := testutils.StartWorkflowStub(t)
	config := branchingConfig(branchingSteps)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "steps.0.switch.cases.#", "2"),
					resource.TestCheckResourceAttr(address, "steps.4.llm_condition.options.1.name", "no"),
					resource.TestCheckResourceAttr(address, "steps.2.change_state_action.change_status_details.status", "in_progress"),
				),
			},
			{Config: config, PlanOnly: true},
			{Config: config, ResourceName: address, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"apply_on_existing", "priority"}},
			{Config: config, Check: func(*terraform.State) error {
				if got := len(stub.Writes("PATCH")); got != 0 {
					return fmt.Errorf("an unchanged configuration sent %d update request(s)", got)
				}
				return nil
			}},
		},
	})
}

func TestWorkflowLlmConditionRejectsBadOptionNamesAtPlanTime(t *testing.T) {
	testutils.StartWorkflowStub(t)
	steps := func(options string) string {
		return fmt.Sprintf(`
    { id = "route", llm_condition = { prompt = "p", options = [%s], default = "end" } },
    { id = "end", end = {} },`, options)
	}
	cases := map[string]struct{ options, want string }{
		"reserved":  {`{ name = "none of the above", next = "end" }`, "is reserved"},
		"duplicate": {`{ name = "a", next = "end" }, { name = "A", next = "end" }`, "must be unique"},
		"empty":     {`{ name = " ", next = "end" }`, "must not be empty"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      branchingConfig(steps(tc.options)),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(tc.want),
				}},
			})
		})
	}
}

func TestWorkflowBranchingGraphErrorsAtPlanTime(t *testing.T) {
	testutils.StartWorkflowStub(t)
	steps := `
    { id = "route", next = "end", switch = { cases = [{ query = ` + query + `, next = "end" }], default = "end" } },
    { id = "end", end = {} },`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      branchingConfig(steps),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile("must not set `next`"),
		}},
	})
}
