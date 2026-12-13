package workflow_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"terraform-provider-orcasecurity/orcasecurity"
	"terraform-provider-orcasecurity/orcasecurity/internal/testutils"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	address = "orcasecurity_workflow.t"
	query   = `jsonencode({ models = ["Alert"], type = "object_set" })`
)

type workflowConfig struct {
	name     string
	extra    string
	seconds  int
	start    string
	priority int
}

func (c workflowConfig) hcl() string {
	if c.name == "" {
		c.name = "tf-stub-workflow"
	}
	if c.start == "" {
		c.start = "notify"
	}
	priority := ""
	if c.priority > 0 {
		priority = fmt.Sprintf("priority = %d", c.priority)
	}
	return orcasecurity.TestProviderConfig + fmt.Sprintf(`
resource "orcasecurity_workflow" "t" {
  name  = %q
  start = %q
  %s
  %s
  trigger = { sonar_query = %s }
  steps = [
    {
      id   = "notify"
      name = "Notify"
      next = "pause"
      integration_action = { slack_template = { external_config_id = "cfg-slack" } }
    },
    {
      id   = "pause"
      next = "branch"
      wait = { seconds = %d }
    },
    {
      id = "branch"
      condition = {
        case    = { query = %s, next = "snooze" }
        default = "end"
      }
    },
    {
      id   = "snooze"
      next = "end"
      change_state_action = { snooze_template = { days = 3, reason = "" } }
    },
    {
      id  = "end"
      end = {}
    },
  ]
}
`, c.name, c.start, priority, c.extra, query, c.seconds, query)
}

func definitionWrites(stub *testutils.WorkflowStub, method string) (withDefinition int) {
	for _, r := range stub.Writes(method) {
		if _, ok := r.Body["definition"]; ok {
			withDefinition++
		}
	}
	return withDefinition
}

func TestWorkflowLifecycleKeepsVersionUntilDefinitionChanges(t *testing.T) {
	stub := testutils.StartWorkflowStub(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: workflowConfig{seconds: 0}.hcl(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "version", "1"),
					resource.TestCheckResourceAttr(address, "status", "enabled"),
					resource.TestCheckResourceAttr(address, "steps.#", "5"),
					resource.TestCheckResourceAttr(address, "steps.1.wait.seconds", "0"),
					resource.TestCheckResourceAttr(address, "steps.3.change_state_action.snooze_template.reason", ""),
					resource.TestCheckResourceAttrSet(address, "organization_id"),
				),
			},
			{
				Config: workflowConfig{seconds: 0, extra: `description = "renamed only"`}.hcl(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "version", "1"),
					func(*terraform.State) error {
						if got := definitionWrites(stub, "PATCH"); got != 0 {
							return fmt.Errorf("a definition-free change sent the definition %d time(s)", got)
						}
						return nil
					},
				),
			},
			{
				Config: workflowConfig{seconds: 60, extra: `description = "renamed only"`}.hcl(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "version", "2"),
					resource.TestCheckResourceAttr(address, "steps.1.wait.seconds", "60"),
				),
			},
			{
				ResourceName:            address,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"apply_on_existing", "steps.3.change_state_action.snooze_template.reason"},
			},
		},
	})
	if stub.Count() != 0 {
		t.Errorf("workflow was not deleted: %d left", stub.Count())
	}
}

func TestWorkflowKeepsDescriptionAndEndTimeSetInTheUI(t *testing.T) {
	stub := testutils.StartWorkflowStub(t)
	const uiEndTime = "2031-01-01T00:00:00+00:00"
	setInUI := func() {
		stub.Mutate("tf-stub-workflow", func(w map[string]any) { w["description"] = "set in ui"; w["end_time"] = uiEndTime })
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: workflowConfig{}.hcl()},
			{
				PreConfig: setInUI,
				Config:    workflowConfig{}.hcl(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "description", "set in ui"),
					resource.TestCheckResourceAttr(address, "end_time", uiEndTime),
					func(*terraform.State) error {
						if got := len(stub.Writes("PATCH")); got != 0 {
							return fmt.Errorf("an unchanged configuration sent %d PATCH request(s)", got)
						}
						return nil
					},
				),
			},
			{
				Config: workflowConfig{extra: `description = ""
  end_time    = ""`}.hcl(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "description", ""),
					resource.TestCheckResourceAttr(address, "end_time", ""),
				),
			},
		},
	})
}

func TestWorkflowApplyOnExistingIsSentOnlyWithTriggerOrDefinitionWrites(t *testing.T) {
	stub := testutils.StartWorkflowStub(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: workflowConfig{extra: "apply_on_existing = true"}.hcl()},
			{Config: workflowConfig{extra: "apply_on_existing = true\n  description = \"only text\""}.hcl()},
			{Config: workflowConfig{seconds: 5, extra: "apply_on_existing = true\n  description = \"only text\""}.hcl()},
		},
	})
	if posts := stub.Writes("POST"); len(posts) != 1 || !strings.Contains(posts[0].Query, "apply_on_existing=true") {
		t.Fatalf("create must send apply_on_existing: %+v", posts)
	}
	patches := stub.Writes("PATCH")
	if len(patches) != 2 {
		t.Fatalf("expected 2 PATCH requests, got %+v", patches)
	}
	if patches[0].Query != "" {
		t.Errorf("a description-only update must not send apply_on_existing: %q", patches[0].Query)
	}
	if !strings.Contains(patches[1].Query, "apply_on_existing=true") {
		t.Errorf("an update that sends the definition must send apply_on_existing: %q", patches[1].Query)
	}
}

func TestWorkflowApplyOnExistingIsAQueryParameter(t *testing.T) {
	stub := testutils.StartWorkflowStub(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps:                    []resource.TestStep{{Config: workflowConfig{extra: "apply_on_existing = true"}.hcl()}},
	})
	posts := stub.Writes("POST")
	if len(posts) == 0 || !strings.Contains(posts[0].Query, "apply_on_existing=true") {
		t.Fatalf("apply_on_existing must be sent as a query parameter: %+v", posts)
	}
	if _, inBody := posts[0].Body["apply_on_existing"]; inBody {
		t.Error("apply_on_existing must not be in the body")
	}
}

func TestWorkflowNameClashReturnsAClearError(t *testing.T) {
	stub := testutils.StartWorkflowStub(t)
	stub.Create("tf-stub-workflow", nil, "x")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      workflowConfig{}.hcl(),
			ExpectError: regexp.MustCompile(`Workflow with this name already exists`),
		}},
	})
}

func TestWorkflowInvalidGraphFailsAtPlan(t *testing.T) {
	testutils.StartWorkflowStub(t)
	cases := map[string]struct {
		config workflowConfig
		want   string
	}{
		"unknown start": {workflowConfig{start: "nowhere"}, `start references unknown step id "nowhere"`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      tc.config.hcl(),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(regexp.QuoteMeta(tc.want)),
				}},
			})
		})
	}
}

func TestWorkflowStatusAndPriorityDoNotFightWithUIChanges(t *testing.T) {
	stub := testutils.StartWorkflowStub(t)
	stub.Create("other", nil, "x")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: workflowConfig{}.hcl(),
				Check:  resource.TestCheckNoResourceAttr(address, "priority"),
			},
			{
				PreConfig: func() {
					stub.Mutate("tf-stub-workflow", func(w map[string]any) { w["status"] = "disabled_by_user" })
				},
				Config: workflowConfig{}.hcl(),
				Check:  resource.TestCheckResourceAttr(address, "status", "disabled"),
			},
			{
				Config: workflowConfig{priority: 1}.hcl(),
				Check:  resource.TestCheckResourceAttr(address, "priority", "1"),
			},
		},
	})
	puts := 0
	for _, r := range stub.Requests {
		if r.Method == "PUT" && strings.HasSuffix(r.Path, "/priority") {
			puts++
		}
	}
	if puts != 1 {
		t.Errorf("expected exactly one priority PUT, got %d", puts)
	}
}

func TestWorkflowInvalidStepShapesFailAtPlan(t *testing.T) {
	testutils.StartWorkflowStub(t)
	steps := map[string]struct{ steps, want string }{
		"two step types": {`{ id = "a", next = "e", wait = { seconds = 1 }, end = {} }, { id = "e", end = {} }`, `Exactly one of`},
		"end sets next":  {`{ id = "a", next = "a", end = {} }`, `must not set .next.`},
		"missing next":   {`{ id = "a", wait = { seconds = 1 } }, { id = "e", end = {} }`, `requires .next.`},
		"wait too long":  {`{ id = "a", next = "e", wait = { seconds = 31536001 } }, { id = "e", end = {} }`, `seconds`},
	}
	for name, tc := range steps {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config: orcasecurity.TestProviderConfig + fmt.Sprintf(`
resource "orcasecurity_workflow" "t" {
  name    = "tf-stub-invalid"
  start   = "a"
  trigger = { sonar_query = %s }
  steps   = [%s]
}`, query, tc.steps),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(tc.want),
				}},
			})
		})
	}
}

func TestWorkflowBusinessUnitChangeReplacesTheWorkflow(t *testing.T) {
	testutils.StartWorkflowStub(t)
	scoped := func(units string) string {
		return workflowConfig{extra: "business_units = " + units}.hcl()
	}
	var firstID string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: scoped(`["bu-1"]`),
				Check: func(s *terraform.State) error {
					firstID = s.RootModule().Resources[address].Primary.ID
					return nil
				},
			},
			{
				Config: scoped(`["bu-2"]`),
				Check: func(s *terraform.State) error {
					if s.RootModule().Resources[address].Primary.ID == firstID {
						return fmt.Errorf("changing business_units must replace the workflow (the API cannot change them)")
					}
					return nil
				},
			},
			{Config: scoped(`[]`), Check: resource.TestCheckResourceAttr(address, "business_units.#", "0")},
		},
	})
}
