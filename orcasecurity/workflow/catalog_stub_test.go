package workflow_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"terraform-provider-orcasecurity/orcasecurity"
	"terraform-provider-orcasecurity/orcasecurity/api_client"
	"terraform-provider-orcasecurity/orcasecurity/internal/testutils"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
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
		`{ email = [] }`:                       true,
		`{ multi_alerts = true }`:              true,
		`{ email = ["a@example.com"] }`:        false,
		`{ external_config_id = "cfg-email" }`: false,
		`{ asset_tag_keys = ["env"] }`:         false,
		`{ custom_tag_keys = ["team"] }`:       false,
		`{ asset_tag_keys = [] }`:              true,
	} {
		step := resource.TestStep{Config: emailConfig(template), PlanOnly: true}
		if wantErr {
			step.ExpectError = regexp.MustCompile("(?si)Missing email target|at least 1")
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

func TestWorkflowRemediationEmptyActionsListFailsValidation(t *testing.T) {
	testutils.StartWorkflowStub(t)
	config := orcasecurity.TestProviderConfig + fmt.Sprintf(`
resource "orcasecurity_workflow" "t" {
  name    = "tf-remediation-empty"
  start   = "fix"
  trigger = { sonar_query = %s }
  steps = [
    { id = "fix", next = "end", integration_action = { remediation_template = { remediation_actions = [] } } },
    { id = "end", end = {} },
  ]
}
`, query)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps:                    []resource.TestStep{{Config: config, PlanOnly: true, ExpectError: regexp.MustCompile("(?si)at least 1")}},
	})
}

func checkNoWrites(stub *testutils.WorkflowStub) func(*terraform.State) error {
	return func(*terraform.State) error {
		if got := len(stub.Writes("PATCH")) + len(stub.Writes("PUT")); got != 0 {
			return fmt.Errorf("an unchanged configuration sent %d write(s)", got)
		}
		return nil
	}
}

func checkLastWriteHasNoDefinition(stub *testutils.WorkflowStub) func(*terraform.State) error {
	return func(*terraform.State) error {
		writes := append(stub.Writes("PATCH"), stub.Writes("PUT")...)
		if len(writes) != 1 {
			return fmt.Errorf("expected exactly one PATCH/PUT, got %d", len(writes))
		}
		if _, ok := writes[0].Body["definition"]; ok {
			return fmt.Errorf("a name-only change sent a definition: %v", writes[0].Body)
		}
		return nil
	}
}

func TestWorkflowEmailEmptyListsFailValidation(t *testing.T) {
	testutils.StartWorkflowStub(t)
	for _, attr := range []string{"email", "asset_tag_keys", "custom_tag_keys"} {
		t.Run(attr, func(t *testing.T) {
			config := orcasecurity.TestProviderConfig + fmt.Sprintf(`
resource "orcasecurity_workflow" "t" {
  name    = "tf-email-empty"
  start   = "mail"
  trigger = { sonar_query = %s }
  steps = [
    { id = "mail", next = "end", integration_action = { email_template = { %s = [], external_config_id = "00000000-0000-4000-8000-0000000000aa" } } },
    { id = "end", end = {} },
  ]
}
`, query, attr)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
				Steps:                    []resource.TestStep{{Config: config, PlanOnly: true, ExpectError: regexp.MustCompile("(?si)at least 1")}},
			})
		})
	}
}

type uiShape struct {
	actionType int
	data       map[string]any
	ext        any
	template   string
}

var uiShapes = map[string]uiShape{
	"email tags only with empty email": {
		api_client.AutomationEmailID,
		map[string]any{"email": []any{}, "asset_tag_keys": []any{"env"}, "custom_tag_keys": []any{}, "multi_alerts": false},
		nil,
		`email_template = { asset_tag_keys = ["env"], multi_alerts = false }`,
	},
	"email empty with external config": {
		api_client.AutomationEmailID,
		map[string]any{"email": []any{}, "multi_alerts": false},
		"00000000-0000-4000-8000-0000000000aa",
		`email_template = { external_config_id = "00000000-0000-4000-8000-0000000000aa", multi_alerts = false }`,
	},
	"email address list with repeats and mixed case": {
		api_client.AutomationEmailID,
		map[string]any{"email": []any{"b@example.com", "A@example.com", "b@example.com"}, "asset_tag_keys": []any{}, "multi_alerts": true},
		nil,
		`email_template = { email = ["b@example.com", "A@example.com", "b@example.com"], multi_alerts = true }`,
	},
	"remediation single": {
		20,
		map[string]any{"remediation_action": "AWS-S3-004", "remediation_actions": []any{}},
		nil,
		`remediation_template = { remediation_action = "AWS-S3-004" }`,
	},
	"remediation per alert type": {
		20,
		map[string]any{"remediation_actions": []any{map[string]any{"alert_type": "S3 Bucket Should Enforce HTTPS", "action": "AWS-S3-006"}}},
		nil,
		`remediation_template = { remediation_actions = [{ alert_type = "S3 Bucket Should Enforce HTTPS", action = "AWS-S3-006" }] }`,
	},
}

const importedName = "tf-imported-ui"

func (c uiShape) createInStub(stub *testutils.WorkflowStub) {
	stub.Create(importedName, []any{
		map[string]any{"id": "step", "next": "end", "action": map[string]any{
			"type": "integration_action", "action_type": c.actionType,
			"params": map[string]any{"data": c.data, "external_config_id": c.ext},
		}},
		map[string]any{"id": "end", "action": map[string]any{"type": "end"}},
	}, "step")
}

func (c uiShape) config(name string) string {
	return orcasecurity.TestProviderConfig + fmt.Sprintf(`
resource "orcasecurity_workflow" "t" {
  name    = %q
  start   = "step"
  trigger = { sonar_query = %s }
  steps = [
    { id = "step", next = "end", integration_action = { %s } },
    { id = "end", end = {} },
  ]
}
`, name, query, c.template)
}

const importedID = "00000000-0000-4000-8000-000000000001"

func TestWorkflowImportedUIShapesPlanNoChangesAndSendNoDefinition(t *testing.T) {
	for name, c := range uiShapes {
		t.Run(name, func(t *testing.T) {
			stub := testutils.StartWorkflowStub(t)
			c.createInStub(stub)
			config := c.config(importedName)
			var version string
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
				TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_7_0)},
				Steps: []resource.TestStep{
					{Config: config, ResourceName: address, ImportState: true, ImportStateId: importedID, ImportStatePersist: true},
					{Config: config, PlanOnly: true},
					{Config: config, Check: resource.ComposeAggregateTestCheckFunc(checkNoWrites(stub), func(s *terraform.State) error {
						version = s.RootModule().Resources[address].Primary.Attributes["version"]
						return nil
					})},
					{
						Config: c.config(importedName + "-renamed"),
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttr(address, "name", importedName+"-renamed"),
							checkLastWriteHasNoDefinition(stub),
							func(s *terraform.State) error {
								if got := s.RootModule().Resources[address].Primary.Attributes["version"]; got != version {
									return fmt.Errorf("version changed from %s to %s", version, got)
								}
								return nil
							},
						),
					},
				},
			})
		})
	}
}

func TestWorkflowImportWithGeneratedConfigPlansNoChanges(t *testing.T) {
	for name, c := range uiShapes {
		t.Run(name, func(t *testing.T) {
			c.createInStub(testutils.StartWorkflowStub(t))
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
				TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_7_0)},
				Steps: []resource.TestStep{{
					Config:          orcasecurity.TestProviderConfig,
					ResourceName:    address,
					ImportState:     true,
					ImportStateKind: resource.ImportBlockWithID,
					ImportStateId:   importedID,
					GenerateConfig:  true,
				}},
			})
		})
	}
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
