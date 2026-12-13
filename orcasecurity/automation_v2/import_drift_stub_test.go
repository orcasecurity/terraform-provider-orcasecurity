package automation_v2_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"terraform-provider-orcasecurity/orcasecurity"
	"terraform-provider-orcasecurity/orcasecurity/api_client"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

type driftCase struct {
	name    string
	top     string
	block   string
	actions []any
	doc     map[string]any
}

func action(actionType int, data map[string]any, extra ...any) map[string]any {
	a := map[string]any{"type": actionType, "data": data}
	for i := 0; i+1 < len(extra); i += 2 {
		a[extra[i].(string)] = extra[i+1]
	}
	return a
}

var externalConfigTemplates = map[string]int{
	"slack_template":                   api_client.AutomationSlackID,
	"pager_duty_template":              api_client.AutomationPagerDutyID,
	"opsgenie_template":                api_client.AutomationOpsgenieID,
	"ms_teams_template":                api_client.AutomationMsTeamsID,
	"sumo_logic_template":              api_client.AutomationSumoLogicID,
	"azure_sentinel_template":          api_client.AutomationAzureSentinelID,
	"splunk_template":                  api_client.AutomationSplunkID,
	"aws_security_hub_template":        api_client.AutomationAWSSecurityHubID,
	"chronicle_template":               api_client.AutomationChronicleID,
	"servicenow_incidents_template":    api_client.AutomationServiceNowIncidentsID,
	"servicenow_si_incidents_template": api_client.AutomationServiceNowSIIncidentsID,
	"monday_template":                  api_client.AutomationMondayID,
	"linear_template":                  api_client.AutomationLinearID,
	"gcp_pub_sub_template":             api_client.AutomationGcpPubSubID,
	"aws_sqs_template":                 api_client.AutomationAwsSqsID,
	"aws_sns_template":                 api_client.AutomationAwsSnsID,
	"aws_security_lake_template":       api_client.AutomationAwsSecurityLakeID,
	"snowflake_template":               api_client.AutomationSnowflakeID,
	"coralogix_template":               api_client.AutomationCoralogixID,
	"cribl_template":                   api_client.AutomationCriblID,
	"webhook_template":                 api_client.AutomationWebhookID,
	"tines_template":                   api_client.AutomationTinesID,
	"torq_template":                    api_client.AutomationTorqID,
	"opus_template":                    api_client.AutomationOpusID,
	"panther_template":                 api_client.AutomationPantherID,
}

func driftCases() []driftCase {
	var cases []driftCase
	attrs := make([]string, 0, len(externalConfigTemplates))
	for attr := range externalConfigTemplates {
		attrs = append(attrs, attr)
	}
	sort.Strings(attrs)
	for _, attr := range attrs {
		cases = append(cases, driftCase{
			name:    attr,
			block:   fmt.Sprintf("  %s = { external_config_id = \"cfg-1\" }", attr),
			actions: []any{action(externalConfigTemplates[attr], map[string]any{}, "external_config", "cfg-1")},
		})
	}
	reasonCases := []struct {
		attr, label string
		actionType  int
		extra       map[string]any
		required    string
	}{
		{"alert_dismissal_details", "dismissal", api_client.AutomationAlertDismissalID, map[string]any{}, ""},
		{"alert_score_decrease_details", "score_decrease", api_client.AutomationAlertScoreChangeID, map[string]any{"decrease_orca_score": 1}, ""},
		{"alert_score_increase_details", "score_increase", api_client.AutomationAlertScoreChangeID, map[string]any{"increase_orca_score": 1}, ""},
		{"alert_score_specify_details", "score_specify", api_client.AutomationAlertScoreChangeID, map[string]any{"change_orca_score": 7.5}, "new_score = 7.5"},
		{"snooze_template", "snooze", api_client.AutomationSnoozeID, map[string]any{"days": 3}, "days = 3"},
	}
	variants := []struct {
		label, hcl string
		data       map[string]any
	}{
		{"omitted", "", map[string]any{}},
		{"reason_only", `reason = "r"`, map[string]any{"reason": "r"}},
		{"both", `reason = "r"
    justification = "j"`, map[string]any{"reason": "r", "justification": "j"}},
		{"empty_strings", `reason = ""
    justification = ""`, map[string]any{}},
	}
	for _, rc := range reasonCases {
		for _, v := range variants {
			data := map[string]any{}
			for k, val := range rc.extra {
				data[k] = val
			}
			for k, val := range v.data {
				data[k] = val
			}
			cases = append(cases, driftCase{
				name:    rc.label + "/" + v.label,
				block:   fmt.Sprintf("  %s = {\n    %s\n    %s\n  }", rc.attr, rc.required, v.hcl),
				actions: []any{action(rc.actionType, data)},
			})
		}
	}
	for _, p := range []struct {
		attr string
		typ  int
	}{
		{"jira_cloud_template", api_client.AutomationJiraID},
		{"jira_server_template", api_client.AutomationJiraServerID},
		{"azure_devops_template", api_client.AutomationAzureDevopsID},
	} {
		cases = append(cases,
			driftCase{
				name:    p.attr + "/no_parent",
				block:   fmt.Sprintf("  %s = { external_config_id = \"cfg-1\" }", p.attr),
				actions: []any{action(p.typ, map[string]any{}, "external_config", "cfg-1")},
			},
			driftCase{
				name:    p.attr + "/parent_issue",
				block:   fmt.Sprintf("  %s = {\n    external_config_id = \"cfg-1\"\n    parent_issue = \"PRJ-1\"\n  }", p.attr),
				actions: []any{action(p.typ, map[string]any{"parent_id": "PRJ-1"}, "external_config", "cfg-1")},
			})
	}
	cases = append(cases,
		driftCase{
			name:    "email/addresses",
			block:   `  email_template = { email = ["a@example.com"], multi_alerts = true }`,
			actions: []any{action(api_client.AutomationEmailID, map[string]any{"email": []any{"a@example.com"}, "multi_alerts": true})},
		},
		driftCase{
			name:    "email/tags_no_multi_alerts",
			block:   `  email_template = { asset_tag_keys = ["owner"], custom_tag_keys = ["team"] }`,
			actions: []any{action(api_client.AutomationEmailID, map[string]any{"asset_tag_keys": []any{"owner"}, "custom_tag_keys": []any{"team"}})},
		},
		driftCase{
			name:    "email/multi_alerts_false",
			block:   `  email_template = { email = ["a@example.com"], multi_alerts = false }`,
			actions: []any{action(api_client.AutomationEmailID, map[string]any{"email": []any{"a@example.com"}, "multi_alerts": false})},
		},
		driftCase{
			name:    "datadog_template",
			block:   `  datadog_template = { external_config_id = "cfg-1", type = "LOGS" }`,
			actions: []any{action(api_client.AutomationDatadogID, map[string]any{"type": "LOGS"}, "external_config", "cfg-1")},
		},
		driftCase{
			name:    "api_token_template",
			block:   `  api_token_template = { external_config_id = "tok-1" }`,
			actions: []any{action(api_client.AutomationSiemID, map[string]any{}, "siem_token", "tok-1")},
		},
		driftCase{
			name:    "remediation_template",
			block:   `  remediation_template = { remediation_action = "AWS-S3-004" }`,
			actions: []any{action(api_client.AutomationRemediationID, map[string]any{"remediation_action": "AWS-S3-004"})},
		},
	)
	dismissal := []any{action(api_client.AutomationAlertDismissalID, map[string]any{"reason": "stub"})}
	dismissalHCL := "  alert_dismissal_details = { reason = \"stub\" }"
	cases = append(cases,
		driftCase{name: "top/business_units", top: `  business_units = ["bu-1"]`, block: dismissalHCL, actions: dismissal, doc: map[string]any{"business_units": []any{"bu-1"}}},
		driftCase{name: "top/end_time", top: `  end_time = "2099-01-01T00:00:00Z"`, block: dismissalHCL, actions: dismissal, doc: map[string]any{"end_time": "2099-01-01T00:00:00Z"}},
		driftCase{name: "top/status_disabled", top: ``, block: dismissalHCL, actions: dismissal, doc: map[string]any{"status": "disabled"}},
		driftCase{
			name: "top/sonar_with", block: dismissalHCL, actions: dismissal,
			doc: map[string]any{"filter": map[string]any{"sonar_query": map[string]any{
				"models": []any{"Alert"}, "type": "object_set",
				"with": map[string]any{"type": "operation", "operator": "and", "values": []any{map[string]any{"type": "str", "key": "Name", "values": []any{"x"}, "operator": "eq"}}},
			}}},
		},
		driftCase{name: "top/end_time_server_offset", top: `  end_time = "2099-01-01T00:00:00Z"`, block: dismissalHCL, actions: dismissal, doc: map[string]any{"end_time": "2099-01-01T03:00:00+03:00"}},
	)
	return cases
}

func normalizedJSON(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func (c driftCase) config() string {
	cfg := automationConfig(c.top, c.block)
	if c.name == "top/status_disabled" {
		cfg = strings.Replace(cfg, `"enabled"`, `"disabled"`, 1)
	}
	if c.name == "top/sonar_with" {
		cfg = strings.Replace(cfg, `type   = "object_set"`, `type   = "object_set"
      with = {
        type     = "operation"
        operator = "and"
        values   = [{ type = "str", key = "Name", values = ["x"], operator = "eq" }]
      }`, 1)
	}
	return cfg
}

func (c driftCase) seedDoc() map[string]any {
	doc := map[string]any{"name": "desc-stub", "description": "", "actions": c.actions}
	for k, v := range c.doc {
		doc[k] = v
	}
	return doc
}

func TestAutomationV2Templates_CreateSendsExpectedAction(t *testing.T) {
	for _, c := range driftCases() {
		t.Run(c.name, func(t *testing.T) {
			stub := startAutomationStub(t)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: c.config(),
						Check: func(*terraform.State) error {
							w := stub.writeBodies()
							if len(w) != 1 {
								t.Fatalf("expected one create, got %d", len(w))
							}
							got := normalizedJSON(t, w[0]["actions"])
							if want := normalizedJSON(t, c.actions); !reflect.DeepEqual(got, want) {
								t.Errorf("actions sent = %v, want %v", got, want)
							}
							return nil
						},
					},
					{Config: c.config(), PlanOnly: true},
				},
			})
		})
	}
}

func TestAutomationV2Templates_ImportedStateHasNoDiff(t *testing.T) {
	for _, c := range driftCases() {
		t.Run(c.name, func(t *testing.T) {
			stub := startAutomationStub(t)
			stub.seed(c.seedDoc())
			cfg := c.config()
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{Config: cfg, ResourceName: stubAddr, ImportState: true, ImportStatePersist: true, ImportStateId: "auto-1"},
					{Config: cfg, PlanOnly: true},
				},
			})
		})
	}
}

func driftCaseByName(t *testing.T, name string) driftCase {
	t.Helper()
	for _, c := range driftCases() {
		if c.name == name {
			return c
		}
	}
	t.Fatalf("no drift case %q", name)
	return driftCase{}
}

func TestAutomationV2_PriorityOnlyChangeAfterImportUsesPriorityEndpointOnly(t *testing.T) {
	c := driftCaseByName(t, "top/end_time_server_offset")
	c.doc["priority"] = 1
	stub := startAutomationStub(t)
	stub.seed(c.seedDoc())
	withPriority := strings.Replace(c.config(), `  end_time =`, "  priority = 2\n  end_time =", 1)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: c.config(), ResourceName: stubAddr, ImportState: true, ImportStatePersist: true, ImportStateId: "auto-1"},
			{
				Config: withPriority,
				Check: func(*terraform.State) error {
					for _, call := range stub.callLog() {
						if strings.HasPrefix(call, "PUT /api/automations/auto-1") && call != "PUT /api/automations/auto-1/priority" || strings.HasPrefix(call, "PATCH") {
							t.Errorf("unexpected write %s", call)
						}
					}
					if len(stub.writeBodies()) != 0 {
						t.Errorf("automation body must not be written, got %v", stub.writeBodies())
					}
					return nil
				},
			},
			{Config: withPriority, PlanOnly: true},
		},
	})
}

func TestAutomationV2_RemovingReasonClearsIt(t *testing.T) {
	stub := startAutomationStub(t)
	set := automationConfig("", "  alert_dismissal_details = {\n    reason = \"r\"\n    justification = \"j\"\n  }")
	cleared := automationConfig("", "  alert_dismissal_details = {\n    justification = \"j\"\n  }")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: set},
			{
				Config: cleared,
				Check: func(*terraform.State) error {
					actions, _ := stub.lastWrite()["actions"].([]any)
					data, _ := actions[0].(map[string]any)["data"].(map[string]any)
					if _, sent := data["reason"]; sent || data["justification"] != "j" {
						t.Errorf("update data = %v, want reason cleared and justification kept", data)
					}
					return nil
				},
			},
			{Config: cleared, PlanOnly: true},
		},
	})
}

func TestAutomationV2_EndTimeChangeRewrittenByServerConverges(t *testing.T) {
	stub := startAutomationStub(t)
	stub.endTimeOffset = time.FixedZone("", 3*3600)
	cfg := func(endTime string) string {
		return automationConfig(fmt.Sprintf("  end_time = %q", endTime), "  alert_dismissal_details = { reason = \"stub\" }")
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg("2099-01-01T00:00:00Z")},
			{Config: cfg("2099-02-01T00:00:00Z")},
			{Config: cfg("2099-02-01T00:00:00Z"), PlanOnly: true},
		},
	})
}
