package workflow

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"terraform-provider-orcasecurity/orcasecurity/action_templates"
	"terraform-provider-orcasecurity/orcasecurity/api_client"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const testQuery = `{"models":["Alert"],"type":"object_set"}`

func str(v string) types.String { return types.StringValue(v) }

func steps() []stepModel {
	return []stepModel{
		{ID: str("notify"), Name: str("Notify"), Next: str("snooze"), IntegrationAction: &integrationActionModel{
			SlackTemplate: &action_templates.ExternalConfig{ExternalConfigID: str("cfg-slack")},
		}},
		{ID: str("snooze"), Next: str("ticket"), ChangeStateAction: &changeStateActionModel{
			Snooze: &action_templates.Snooze{Days: types.Int64Value(7), Reason: str("r"), Justification: types.StringNull()},
		}},
		{ID: str("ticket"), Next: str("pause"), IntegrationAction: &integrationActionModel{
			JiraCloudTemplate: &action_templates.ExternalConfigWithParent{ExternalConfigID: str("cfg-jira"), ParentIssueID: str("PROJ-1")},
		}},
		{ID: str("pause"), Next: str("branch"), Wait: &waitModel{Seconds: types.Int64Value(0)}},
		{ID: str("branch"), Condition: &conditionModel{
			Case:    &conditionCaseModel{Query: jsontypes.NewNormalizedValue(testQuery), Next: str("score")},
			Default: str("end"),
		}},
		{ID: str("score"), Next: str("end"), ChangeStateAction: &changeStateActionModel{
			ScoreSpecify: &action_templates.ScoreSpecify{NewScore: types.Float64Value(7.5), Reason: types.StringNull(), Justification: types.StringNull()},
		}},
		{ID: str("end"), End: &endModel{}},
	}
}

func roundTrip(t *testing.T, in []stepModel) []stepModel {
	t.Helper()
	def, err := definitionToAPI(&workflowModel{Start: str("notify"), Steps: in})
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	var decoded api_client.WorkflowDefinition
	if err := json.Unmarshal(wire, &decoded); err != nil {
		t.Fatal(err)
	}
	out, diags := stepsFromAPI(context.Background(), decoded.Steps, nil)
	if diags.HasError() {
		t.Fatal(diags)
	}
	return out
}

func TestStepsRoundTripThroughWireFormat(t *testing.T) {
	in := steps()
	got := roundTrip(t, in)
	for i := range in {
		in[i].Name = types.StringNull()
	}
	in[0].Name = str("Notify")
	in[1].ChangeStateAction.Snooze.Justification = types.StringNull()
	if !reflect.DeepEqual(got, in) {
		for i := range in {
			if !reflect.DeepEqual(got[i], in[i]) {
				t.Errorf("step %d differs:\n got %+v\nwant %+v", i, got[i], in[i])
			}
		}
	}
}

func TestIntegrationWireShape(t *testing.T) {
	def, err := definitionToAPI(&workflowModel{Start: str("notify"), Steps: steps()})
	if err != nil {
		t.Fatal(err)
	}
	wire, _ := json.Marshal(def.Steps[0])
	want := `{"id":"notify","name":"Notify","next":"snooze","action":{"type":"integration_action","action_type":2,"params":{"data":{},"external_config_id":"cfg-slack"}}}`
	if string(wire) != want {
		t.Errorf("unexpected wire form:\n got %s\nwant %s", wire, want)
	}
	wait, _ := json.Marshal(def.Steps[3])
	if string(wait) != `{"id":"pause","next":"branch","action":{"type":"wait","seconds":0}}` {
		t.Errorf("wait step must send seconds 0: %s", wait)
	}
	cond, _ := json.Marshal(def.Steps[4])
	if string(cond) != `{"id":"branch","action":{"type":"condition","cases":[{"query":`+testQuery+`,"next":"score"}],"default":"end"}}` {
		t.Errorf("unexpected condition wire form: %s", cond)
	}
}

func TestEmptyStringsSurviveRefresh(t *testing.T) {
	prior := []stepModel{{ID: str("d"), Name: str(""), Next: str("end"), ChangeStateAction: &changeStateActionModel{
		Dismissal: &action_templates.ReasonJustification{Reason: str(""), Justification: str("")},
	}}, {ID: str("end"), End: &endModel{}}}
	def, err := definitionToAPI(&workflowModel{Start: str("d"), Steps: prior})
	if err != nil {
		t.Fatal(err)
	}
	got, diags := stepsFromAPI(context.Background(), def.Steps, prior)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if !reflect.DeepEqual(got, prior) {
		t.Errorf("empty strings must be kept from prior state:\n got %+v\nwant %+v", got, prior)
	}
}

func TestEveryIntegrationFieldHasACodecThatRoundTrips(t *testing.T) {
	typ := reflect.TypeOf(integrationActionModel{})
	if typ.NumField() != len(integrationCodecs) {
		t.Fatalf("%d integration fields but %d codecs", typ.NumField(), len(integrationCodecs))
	}
	for i := 0; i < typ.NumField(); i++ {
		attr := typ.Field(i).Tag.Get("tfsdk")
		t.Run(attr, func(t *testing.T) {
			codec := codecByAttr(t, attr)
			model := &integrationActionModel{}
			field := reflect.ValueOf(model).Elem().Field(i)
			field.Set(sampleValue(field.Type()))
			if attr == "remediation_template" {
				model.RemediationTemplate.RemediationAction = types.StringNull()
			}
			action, ok := integrationToAPI(model)
			if !ok || action.ActionType != codec.actionType() || action.Type != "integration_action" {
				t.Fatalf("unexpected action: %+v ok=%v", action, ok)
			}
			wire, _ := json.Marshal(action)
			var decoded api_client.WorkflowAction
			_ = json.Unmarshal(wire, &decoded)
			back, err := integrationFromAPI(decoded)
			if err != nil || !reflect.DeepEqual(back, model) {
				t.Errorf("round trip mismatch: err=%v\n got %+v\nwant %+v", err, back, model)
			}
		})
	}
}

func TestIntegrationFromAPIRejectsUnsupportedActionType(t *testing.T) {
	_, err := integrationFromAPI(api_client.WorkflowAction{Type: "integration_action", ActionType: api_client.AutomationOpusID})
	if err == nil {
		t.Error("expected an error for an action type the provider does not manage")
	}
}

func TestDefinitionChangedIgnoresNonDefinitionFields(t *testing.T) {
	plan := &workflowModel{Name: str("a"), Start: str("notify"), Steps: steps()}
	state := &workflowModel{Name: str("b"), Start: str("notify"), Steps: steps()}
	changed, err := definitionChanged(plan, state)
	if err != nil || changed {
		t.Errorf("identical definitions reported as changed: %v %v", changed, err)
	}
	plan.Steps[3].Wait.Seconds = types.Int64Value(60)
	if changed, _ = definitionChanged(plan, state); !changed {
		t.Error("a changed step must be reported")
	}
	plan = &workflowModel{Start: str("pause"), Steps: steps()}
	if changed, _ = definitionChanged(plan, state); !changed {
		t.Error("a changed start must be reported")
	}
}

func TestDefinitionChangedIgnoresJSONKeyOrder(t *testing.T) {
	plan := &workflowModel{Start: str("branch"), Steps: steps()}
	state := &workflowModel{Start: str("branch"), Steps: steps()}
	state.Steps[4].Condition.Case.Query = jsontypes.NewNormalizedValue(`{"type":"object_set", "models":["Alert"]}`)
	if changed, _ := definitionChanged(plan, state); changed {
		t.Error("key order and whitespace must not count as a change")
	}
}

func TestDefinitionChangedIgnoresStepOrder(t *testing.T) {
	plan := &workflowModel{Start: str("notify"), Steps: steps()}
	reversed := steps()
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	if changed, err := definitionChanged(plan, &workflowModel{Start: str("notify"), Steps: reversed}); err != nil || changed {
		t.Errorf("reordered steps must not count as a change: %v %v", changed, err)
	}
}

func TestRefreshKeepsPriorStepOrderAndAppendsNewSteps(t *testing.T) {
	prior := steps()
	def, err := definitionToAPI(&workflowModel{Start: str("notify"), Steps: prior})
	if err != nil {
		t.Fatal(err)
	}
	api := append([]api_client.WorkflowStep{{ID: "added", Action: api_client.WorkflowAction{Type: actionTypeEnd}}}, def.Steps...)
	for i, j := 1, len(api)-1; i < j; i, j = i+1, j-1 {
		api[i], api[j] = api[j], api[i]
	}
	got, diags := stepsFromAPI(context.Background(), api, prior)
	if diags.HasError() {
		t.Fatal(diags)
	}
	ids := make([]string, len(got))
	for i, s := range got {
		ids[i] = s.ID.ValueString()
	}
	want := make([]string, 0, len(prior)+1)
	for _, s := range prior {
		want = append(want, s.ID.ValueString())
	}
	want = append(want, "added")
	if !reflect.DeepEqual(ids, want) {
		t.Errorf("step order = %v, want %v", ids, want)
	}
}

func sampleValue(ptr reflect.Type) reflect.Value {
	value := reflect.New(ptr.Elem())
	for i := 0; i < value.Elem().NumField(); i++ {
		field := value.Elem().Field(i)
		tag := ptr.Elem().Field(i).Tag.Get("tfsdk")
		switch field.Interface().(type) {
		case types.String:
			field.Set(reflect.ValueOf(types.StringValue("v-" + tag)))
		case types.Bool:
			field.Set(reflect.ValueOf(types.BoolValue(true)))
		case types.List:
			if tag == "remediation_actions" {
				pair := types.ObjectValueMust(remediationPairType.AttrTypes, map[string]attr.Value{"alert_type": types.StringValue("v-alert"), "action": types.StringValue("v-action")})
				field.Set(reflect.ValueOf(types.ListValueMust(remediationPairType, []attr.Value{pair})))
				continue
			}
			field.Set(reflect.ValueOf(types.ListValueMust(types.StringType, []attr.Value{types.StringValue("v-" + tag)})))
		}
	}
	return value
}

func remediationPairs(alert, action string) []interface{} {
	return []interface{}{map[string]interface{}{"alert_type": alert, "action": action}}
}

func TestRemediationDecodeNormalisesPayloadShapes(t *testing.T) {
	pair := types.ObjectValueMust(remediationPairType.AttrTypes, map[string]attr.Value{"alert_type": str("a"), "action": str("A-1")})
	cases := map[string]struct {
		data   map[string]interface{}
		single types.String
		pairs  types.List
	}{
		"single only":           {map[string]interface{}{"remediation_action": "S-1"}, str("S-1"), types.ListNull(remediationPairType)},
		"list only":             {map[string]interface{}{"remediation_actions": remediationPairs("a", "A-1")}, types.StringNull(), types.ListValueMust(remediationPairType, []attr.Value{pair})},
		"single and empty list": {map[string]interface{}{"remediation_action": "S-1", "remediation_actions": []interface{}{}}, str("S-1"), types.ListNull(remediationPairType)},
		"both filled":           {map[string]interface{}{"remediation_action": "S-1", "remediation_actions": remediationPairs("a", "A-1")}, types.StringNull(), types.ListValueMust(remediationPairType, []attr.Value{pair})},
		"only empty list":       {map[string]interface{}{"remediation_actions": []interface{}{}}, types.StringNull(), types.ListNull(remediationPairType)},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := remediationCodec().decode(c.data, nil)
			if !got.RemediationAction.Equal(c.single) || !got.RemediationActions.Equal(c.pairs) {
				t.Errorf("got %+v, want single=%v pairs=%v", got, c.single, c.pairs)
			}
		})
	}
}

func TestRemediationSingleActionRoundTrips(t *testing.T) {
	model := &integrationActionModel{RemediationTemplate: &remediationModel{RemediationAction: str("AWS-S3-004"), RemediationActions: types.ListNull(remediationPairType)}}
	action, ok := integrationToAPI(model)
	if !ok {
		t.Fatal("remediation step was not encoded")
	}
	wire, _ := json.Marshal(action)
	var decoded api_client.WorkflowAction
	_ = json.Unmarshal(wire, &decoded)
	back, err := integrationFromAPI(decoded)
	if err != nil || !reflect.DeepEqual(back, model) {
		t.Errorf("round trip mismatch: err=%v\n got %+v\nwant %+v", err, back, model)
	}
}

func TestEmptyStringsFollowStepIDsWhenTheAPIReordersSteps(t *testing.T) {
	prior := []stepModel{
		{ID: str("a"), Name: str(""), Next: str("b"), ChangeStateAction: &changeStateActionModel{
			Dismissal: &action_templates.ReasonJustification{Reason: str(""), Justification: types.StringNull()},
		}},
		{ID: str("b"), Name: types.StringNull(), Next: str("end"), ChangeStateAction: &changeStateActionModel{
			Dismissal: &action_templates.ReasonJustification{Reason: types.StringNull(), Justification: str("")},
		}},
		{ID: str("end"), End: &endModel{}},
	}
	def, err := definitionToAPI(&workflowModel{Start: str("a"), Steps: prior})
	if err != nil {
		t.Fatal(err)
	}
	reordered := []api_client.WorkflowStep{def.Steps[2], def.Steps[1], def.Steps[0]}
	got, diags := stepsFromAPI(context.Background(), reordered, prior)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if !reflect.DeepEqual(got, prior) {
		t.Errorf("empty strings must follow the step id and steps keep the prior order:\n got %+v\nwant %+v", got, prior)
	}
}

func TestConditionQueryFollowsStepIDWhenTheAPIReordersSteps(t *testing.T) {
	spaced := `{"type": "object_set", "models": ["Alert"]}`
	prior := []stepModel{
		{ID: str("end"), End: &endModel{}},
		{ID: str("branch"), Condition: &conditionModel{
			Case:    &conditionCaseModel{Query: jsontypes.NewNormalizedValue(spaced), Next: str("end")},
			Default: str("end"),
		}},
	}
	def, err := definitionToAPI(&workflowModel{Start: str("branch"), Steps: prior})
	if err != nil {
		t.Fatal(err)
	}
	def.Steps[1].Action.Cases[0].Query = json.RawMessage(spaced)
	got, diags := stepsFromAPI(context.Background(), []api_client.WorkflowStep{def.Steps[1], def.Steps[0]}, prior)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if got[1].Condition.Case.Query.ValueString() != spaced {
		t.Errorf("a step matched by id must keep the API query text instead of canonicalising it: %s", got[0].Condition.Case.Query.ValueString())
	}
}

func TestEmptyStringsInsideStepTypesSurviveRefresh(t *testing.T) {
	prior := []stepModel{
		{ID: str("dd"), Next: str("agent"), IntegrationAction: &integrationActionModel{
			DatadogTemplate: &action_templates.Datadog{ExternalConfigID: str("cfg"), Type: str("")},
		}},
		{ID: str("agent"), Next: str("ask"), IntegrationAction: &integrationActionModel{
			AiAgentTemplate: &aiAgentModel{CustomAgentID: str("x"), CoreAgentID: str("")},
		}},
		{ID: str("ask"), LlmCondition: &llmConditionModel{Prompt: str("p"), Default: str("end"), Options: []llmOptionModel{
			{Name: str("yes"), Description: str(""), Next: str("end")},
			{Name: str("no"), Description: types.StringNull(), Next: str("end")},
		}}},
		{ID: str("end"), End: &endModel{}},
	}
	def, err := definitionToAPI(&workflowModel{Start: str("dd"), Steps: prior})
	if err != nil {
		t.Fatal(err)
	}
	wire, _ := json.Marshal(def)
	var decoded api_client.WorkflowDefinition
	_ = json.Unmarshal(wire, &decoded)
	decoded.Steps[2].Action.Options[0], decoded.Steps[2].Action.Options[1] = decoded.Steps[2].Action.Options[1], decoded.Steps[2].Action.Options[0]
	got, diags := stepsFromAPI(context.Background(), decoded.Steps, prior)
	if diags.HasError() {
		t.Fatal(diags)
	}
	want := append([]stepModel(nil), prior...)
	want[2] = stepModel{ID: str("ask"), Next: types.StringNull(), LlmCondition: &llmConditionModel{Prompt: str("p"), Default: str("end"), Options: []llmOptionModel{prior[2].LlmCondition.Options[1], prior[2].LlmCondition.Options[0]}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("empty strings inside step types must be kept:\n got %+v\nwant %+v", got, want)
	}
}
