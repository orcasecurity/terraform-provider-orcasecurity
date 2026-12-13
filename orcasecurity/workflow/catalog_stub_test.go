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
	tokenA = "3b1d7a52-0000-4000-8000-00000000000a"
	tokenB = "3b1d7a52-0000-4000-8000-00000000000b"
)

func catalogConfig(extra string) string {
	return orcasecurity.TestProviderConfig + fmt.Sprintf(`
resource "orcasecurity_workflow" "t" {
  name    = "tf-catalog"
  start   = "lake"
  trigger = { sonar_query = %s }
  %s
  steps = [
    { id = "lake", next = "itsm", integration_action = { aws_security_lake_template = { external_config_id = "cfg-lake" } } },
    { id = "itsm", next = "sir", integration_action = { servicenow_incidents_template = { external_config_id = "cfg-itsm" } } },
    { id = "sir", next = "end", integration_action = { servicenow_si_incidents_template = { external_config_id = "cfg-sir" } } },
    { id = "end", end = {} },
  ]
}
`, query, extra)
}

func TestWorkflowSecurityLakeAndServiceNowStepsSendTheirTypes(t *testing.T) {
	stub := testutils.StartWorkflowStub(t)
	config := catalogConfig("")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, Check: func(*terraform.State) error {
				def := stub.Writes("POST")[0].Body["definition"].(map[string]any)
				steps := def["steps"].([]any)
				action := func(i int) map[string]any { return steps[i].(map[string]any)["action"].(map[string]any) }
				if action(0)["action_type"] != float64(25) {
					return fmt.Errorf("security lake step sent %v", action(0))
				}
				for i, want := range map[int]string{1: "ITSM", 2: "SIR"} {
					data := action(i)["params"].(map[string]any)["data"].(map[string]any)
					if data["type"] != want {
						return fmt.Errorf("step %d data = %v, want type %s", i, data, want)
					}
				}
				return nil
			}},
			{Config: config, PlanOnly: true},
		},
	})
}

func TestWorkflowSiemTokenAttachChangeAndDetach(t *testing.T) {
	siemTokenLifecycle(t, false)
}

func TestWorkflowSiemTokenReportedInsideTheDefinition(t *testing.T) {
	siemTokenLifecycle(t, true)
}

func TestWorkflowSiemTokenCaseDoesNotCauseDrift(t *testing.T) {
	testutils.StartWorkflowStub(t)
	upper := catalogConfig(`siem_token = "` + strings.ToUpper(tokenA) + `"`)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: upper},
			{Config: upper, PlanOnly: true},
		},
	})
}

func TestWorkflowEmailNeedsAUsableTarget(t *testing.T) {
	testutils.StartWorkflowStub(t)
	emailConfig := func(template string) string {
		return orcasecurity.TestProviderConfig + fmt.Sprintf(`
resource "orcasecurity_workflow" "t" {
  name    = "tf-email"
  start   = "mail"
  trigger = { sonar_query = %s }
  steps = [
    { id = "mail", next = "end", integration_action = { email_template = %s } },
    { id = "end", end = {} },
  ]
}
`, query, template)
	}
	for template, wantErr := range map[string]bool{
		`{ email = [] }`:          true,
		`{ multi_alerts = true }`: true,
		`{ email = [], external_config_id = "cfg-email" }`: false,
		`{ email = ["a@example.com"] }`:                    false,
		`{ external_config_id = "cfg-email" }`:             false,
	} {
		step := resource.TestStep{Config: emailConfig(template), PlanOnly: true}
		if wantErr {
			step.ExpectError = regexp.MustCompile("Missing email target")
		} else {
			step.ExpectNonEmptyPlan = true
		}
		resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories, Steps: []resource.TestStep{step}})
	}
}

func siemTokenLifecycle(t *testing.T, inDefinition bool) {
	t.Helper()
	stub := testutils.StartWorkflowStub(t)
	stub.SiemTokenInDefinition = inDefinition
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: catalogConfig(""), Check: resource.TestCheckResourceAttr(address, "siem_token", "")},
			{Config: catalogConfig(`siem_token = "` + tokenA + `"`), Check: resource.TestCheckResourceAttr(address, "siem_token", tokenA)},
			{Config: catalogConfig(""), PlanOnly: true},
			{Config: catalogConfig(`siem_token = "` + tokenB + `"`), Check: resource.TestCheckResourceAttr(address, "siem_token", tokenB)},
			{Config: catalogConfig(`siem_token = ""`), Check: func(*terraform.State) error {
				patches := stub.Writes("PATCH")
				last := patches[len(patches)-1].Body["definition"].(map[string]any)
				if _, sent := last["siem_token"]; sent {
					return fmt.Errorf("detaching must send a definition without siem_token: %v", last)
				}
				return nil
			}},
			{Config: catalogConfig(`siem_token = ""`), PlanOnly: true},
		},
	})
}

func TestWorkflowSiemTokenMustBeAUUID(t *testing.T) {
	testutils.StartWorkflowStub(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      catalogConfig(`siem_token = "nope"`),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile("UUID"),
		}},
	})
}

func TestWorkflowRemediationAndLambdaStepsApplyWithoutDrift(t *testing.T) {
	testutils.StartWorkflowStub(t)
	config := orcasecurity.TestProviderConfig + fmt.Sprintf(`
resource "orcasecurity_workflow" "t" {
  name    = "tf-remediation"
  start   = "fix"
  trigger = { sonar_query = %s }
  steps = [
    { id = "fix", next = "fn", integration_action = { remediation_template = { remediation_action = "AWS-S3-004" } } },
    { id = "fn", next = "end", integration_action = { lambda_template = { external_config_id = "cfg-lambda" } } },
    { id = "end", end = {} },
  ]
}
`, query)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, Check: resource.TestCheckResourceAttr(address, "steps.1.integration_action.lambda_template.external_config_id", "cfg-lambda")},
			{Config: config, PlanOnly: true},
		},
	})
}

func TestWorkflowRemediationPerAlertTypeActionsApplyWithoutDrift(t *testing.T) {
	testutils.StartWorkflowStub(t)
	config := orcasecurity.TestProviderConfig + fmt.Sprintf(`
resource "orcasecurity_workflow" "t" {
  name    = "tf-remediation-pairs"
  start   = "fix"
  trigger = { sonar_query = %s }
  steps = [
    { id = "fix", next = "end", integration_action = { remediation_template = { remediation_actions = [
      { alert_type = "S3 Bucket Object Versioning not Enabled", action = "AWS-S3-003" },
      { alert_type = "S3 Bucket Should Enforce HTTPS", action = "AWS-S3-006" },
    ] } } },
    { id = "end", end = {} },
  ]
}
`, query)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, Check: resource.TestCheckResourceAttr(address, "steps.0.integration_action.remediation_template.remediation_actions.1.action", "AWS-S3-006")},
			{Config: config, PlanOnly: true},
		},
	})
}

func TestWorkflowRemediationNeedsExactlyOneOfActionAndActions(t *testing.T) {
	testutils.StartWorkflowStub(t)
	both := orcasecurity.TestProviderConfig + fmt.Sprintf(`
resource "orcasecurity_workflow" "t" {
  name    = "tf-remediation-both"
  start   = "fix"
  trigger = { sonar_query = %s }
  steps = [
    { id = "fix", next = "end", integration_action = { remediation_template = { remediation_action = "AWS-S3-004", remediation_actions = [{ alert_type = "x", action = "AWS-S3-003" }] } } },
    { id = "end", end = {} },
  ]
}
`, query)
	none := strings.Replace(both, `remediation_action = "AWS-S3-004", remediation_actions = [{ alert_type = "x", action = "AWS-S3-003" }]`, ``, 1)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: both, PlanOnly: true, ExpectError: regexp.MustCompile("(?si)exactly one")},
			{Config: none, PlanOnly: true, ExpectError: regexp.MustCompile("(?si)exactly one")},
		},
	})
}

func TestWorkflowSiemTokenCaseOnlyChangeSendsNoDefinition(t *testing.T) {
	stub := testutils.StartWorkflowStub(t)
	lower := catalogConfig(`siem_token = "` + tokenA + `"`)
	upper := catalogConfig(`siem_token = "` + strings.ToUpper(tokenA) + `"`)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: lower, Check: resource.TestCheckResourceAttr(address, "version", "1")},
			{Config: upper, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(address, "version", "1"),
				func(*terraform.State) error {
					for _, method := range []string{"PATCH", "PUT"} {
						if got := len(stub.Writes(method)); got != 0 {
							return fmt.Errorf("a case-only change sent %d %s request(s)", got, method)
						}
					}
					if got := len(stub.Writes("POST")); got != 1 {
						return fmt.Errorf("expected only the initial create POST, got %d", got)
					}
					return nil
				},
			)},
			{Config: upper, PlanOnly: true},
		},
	})
}
