package workflow

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"

	"terraform-provider-orcasecurity/orcasecurity/action_templates"
	"terraform-provider-orcasecurity/orcasecurity/api_client"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestWorkflowIntegrationsMatchTheUICatalog(t *testing.T) {
	catalog := map[string]int32{
		"jira_cloud_template": 10, "jira_server_template": 23, "servicenow_incidents_template": 22, "servicenow_si_incidents_template": 24,
		"azure_devops_template": 17, "monday_template": 38, "linear_template": 40,
		"email_template": 5, "pager_duty_template": 3, "opsgenie_template": 4, "webhook_template": 12, "gcp_pub_sub_template": 13,
		"ms_teams_template": 19, "aws_sqs_template": 33, "aws_sns_template": 34,
		"torq_template": 16, "datadog_template": 18, "sumo_logic_template": 6, "splunk_template": 8, "cribl_template": 29,
		"chronicle_template": 27, "azure_sentinel_template": 7, "moose_template": 25, "aws_security_hub_template": 37,
		"snowflake_template": 26, "tines_template": 30, "coralogix_template": 36, "panther_template": 41,
		"slack_template": 2, "ai_agent_template": 42, "remediation_template": 20, "lambda_template": 43,
	}
	got := map[string]int32{}
	for _, spec := range integrationSpecs {
		got[spec.attr] = spec.actionType
	}
	if !reflect.DeepEqual(got, catalog) {
		var extra, missing []string
		for k := range got {
			if _, ok := catalog[k]; !ok {
				extra = append(extra, k)
			}
		}
		for k := range catalog {
			if _, ok := got[k]; !ok {
				missing = append(missing, k)
			}
		}
		sort.Strings(extra)
		sort.Strings(missing)
		t.Errorf("workflow integrations differ from the catalog: extra %v, missing %v", extra, missing)
	}
}

func TestWorkflowOffersNoGatedOrMislabelledIntegrations(t *testing.T) {
	for _, attr := range []string{"aws_security_lake_template"} {
		if _, ok := integrationSpecByAttr[attr]; ok {
			t.Errorf("workflow must not offer %s", attr)
		}
	}
}

func TestWorkflowReadsActionType25AsMoose(t *testing.T) {
	model, err := integrationFromAPI(api_client.WorkflowAction{Type: "integration_action", ActionType: 25, Params: map[string]interface{}{"data": map[string]interface{}{}, "external_config_id": "cfg"}})
	if err != nil || model.MooseTemplate == nil {
		t.Errorf("action type 25 must read as moose_template: %+v %v", model, err)
	}
}

func TestSharedTemplatesStillOfferSecurityLakeToAutomations(t *testing.T) {
	for _, spec := range action_templates.ExternalConfigSpecs {
		if spec.Attr == "aws_security_lake_template" {
			return
		}
	}
	t.Error("automation_v2 must keep aws_security_lake_template")
}

func TestServiceNowStepsSendTheirIncidentType(t *testing.T) {
	for attr, want := range map[string]string{"servicenow_incidents_template": "ITSM", "servicenow_si_incidents_template": "SIR"} {
		spec := integrationSpecByAttr[attr]
		data, _ := spec.encode(&action_templates.ExternalConfig{ExternalConfigID: types.StringValue("cfg")})
		if data["type"] != want {
			t.Errorf("%s data = %v, want type %s", attr, data, want)
		}
	}
}

func TestSiemTokenIsPartOfTheDefinition(t *testing.T) {
	model := &workflowModel{Start: str("end"), Steps: []stepModel{{ID: str("end"), End: &endModel{}}}, SiemToken: str("3b1d7a52-0000-4000-8000-000000000001")}
	def, err := definitionToAPI(model)
	if err != nil {
		t.Fatal(err)
	}
	wire, _ := json.Marshal(def)
	if string(wire) != `{"start":"end","steps":[{"id":"end","action":{"type":"end"}}],"siem_token":"3b1d7a52-0000-4000-8000-000000000001"}` {
		t.Errorf("unexpected wire form: %s", wire)
	}
	model.SiemToken = str("")
	if def, _ = definitionToAPI(model); def.SiemToken != "" {
		t.Errorf("an empty siem_token must be left out: %+v", def)
	}
	changed, err := definitionChanged(model, &workflowModel{Start: str("end"), Steps: model.Steps, SiemToken: str("x")})
	if err != nil || !changed {
		t.Errorf("a siem_token change must count as a definition change: %v %v", changed, err)
	}
}
