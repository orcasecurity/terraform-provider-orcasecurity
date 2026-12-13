package workflow_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const accAIEnv = "ORCASECURITY_ACC_WORKFLOW_AI"

func TestAccWorkflow_SwitchAndChangeStatus(t *testing.T) {
	name := accName()
	config := accWorkflowWithSteps(name, "", "route", `
    { id = "route", switch = { cases = [{ name = "open", query = `+accStatusQuery+`, next = "status" }], default = "end" } },
    { id = "status", next = "verify", change_state_action = { change_status_details = { status = "in_progress", reason = "tf acceptance test" } } },
    { id = "verify", next = "end", change_state_action = { verify_details = {} } },
    { id = "end", end = {} },`)
	accCase(t,
		resource.TestStep{
			Config: config,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("orcasecurity_workflow.test", "steps.0.switch.cases.0.name", "open"),
				resource.TestCheckResourceAttr("orcasecurity_workflow.test", "steps.1.change_state_action.change_status_details.status", "in_progress"),
			),
		},
		resource.TestStep{Config: config, PlanOnly: true},
		resource.TestStep{
			ResourceName:            "orcasecurity_workflow.test",
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: []string{"apply_on_existing"},
		},
	)
}

func TestAccWorkflow_LlmConditionAndAiFixPr(t *testing.T) {
	if os.Getenv(accAIEnv) == "" {
		t.Skipf("set %s=1 for an organization with AI features enabled", accAIEnv)
	}
	config := accWorkflowWithSteps(accName(), "", "ask", `
    { id = "ask", llm_condition = { prompt = "Is this alert actionable?", options = [{ name = "yes", description = "needs action", next = "fix" }, { name = "no", next = "end" }], default = "end" } },
    { id = "fix", next = "end", ai_fix_pr_action = {} },
    { id = "end", end = {} },`)
	accCase(t,
		resource.TestStep{Config: config},
		resource.TestStep{Config: config, PlanOnly: true},
	)
}

func TestAccWorkflow_SiemToken(t *testing.T) {
	token := os.Getenv("ORCASECURITY_ACC_WORKFLOW_SIEM_TOKEN")
	if token == "" {
		t.Skip("set ORCASECURITY_ACC_WORKFLOW_SIEM_TOKEN to the ID of an unused API token")
	}
	name := accName()
	steps := accDefaultSteps
	with := accWorkflowWithSteps(name, `siem_token = "`+token+`"`, "dismiss", fmt.Sprintf(steps, 0))
	without := accWorkflowWithSteps(name, `siem_token = ""`, "dismiss", fmt.Sprintf(steps, 0))
	accCase(t,
		resource.TestStep{Config: with, Check: resource.TestCheckResourceAttr("orcasecurity_workflow.test", "siem_token", token)},
		resource.TestStep{Config: with, PlanOnly: true},
		resource.TestStep{Config: without, Check: resource.TestCheckResourceAttr("orcasecurity_workflow.test", "siem_token", "")},
		resource.TestStep{Config: without, PlanOnly: true},
	)
}
