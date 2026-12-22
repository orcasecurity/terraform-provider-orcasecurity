package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"terraform-provider-orcasecurity/orcasecurity/api_client"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func newBranchingSteps() []stepModel {
	return []stepModel{
		{ID: str("route"), Switch: &switchModel{
			Cases: []switchCaseModel{
				{Name: str("critical"), Query: jsontypes.NewNormalizedValue(testQuery), Next: str("fix")},
				{Name: types.StringNull(), Query: jsontypes.NewNormalizedValue(testQuery), Next: str("ask")},
			},
			Default: str("end"),
		}},
		{ID: str("fix"), Next: str("status"), AiFixPrAction: &aiFixPrModel{}},
		{ID: str("status"), Next: str("verify"), ChangeStateAction: &changeStateActionModel{
			ChangeStatus: &changeStatusModel{Status: str("in_progress"), Reason: str("triaged"), Justification: types.StringNull()},
		}},
		{ID: str("verify"), Next: str("end"), ChangeStateAction: &changeStateActionModel{Verify: &verifyModel{}}},
		{ID: str("ask"), LlmCondition: &llmConditionModel{
			Prompt: str("Is this exploitable?"),
			Options: []llmOptionModel{
				{Name: str("yes"), Description: str("reachable from the internet"), Next: str("fix")},
				{Name: str("no"), Description: types.StringNull(), Next: str("end")},
			},
			Default: str("end"),
		}},
		{ID: str("end"), End: &endModel{}},
	}
}

func TestBranchingStepsRoundTripThroughWireFormat(t *testing.T) {
	in := newBranchingSteps()
	def, err := definitionToAPI(&workflowModel{Start: str("route"), Steps: in})
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	byID := stepsByID(t, wire)
	for _, id := range []string{"route", "ask"} {
		if _, hasNext := byID[id]["next"]; hasNext {
			t.Errorf("step %s must not carry next: %v", id, byID[id])
		}
	}
	assertSwitchWire(t, actionOf(byID["route"]))
	if got := byID["fix"]["action"]; !reflect.DeepEqual(got, map[string]any{"type": "ai_fix_pr_action"}) {
		t.Errorf("ai fix pr action = %v", got)
	}
	assertChangeStateWire(t, actionOf(byID["status"]), actionOf(byID["verify"]))
	assertLlmWire(t, actionOf(byID["ask"]))

	if out := roundTripBranching(t, wire); !reflect.DeepEqual(out, in) {
		t.Errorf("round trip changed the steps:\n got %+v\nwant %+v", out, in)
	}
}

func stepsByID(t *testing.T, wire []byte) map[string]map[string]any {
	t.Helper()
	var generic map[string]any
	if err := json.Unmarshal(wire, &generic); err != nil {
		t.Fatal(err)
	}
	byID := map[string]map[string]any{}
	for _, raw := range generic["steps"].([]any) {
		step := raw.(map[string]any)
		byID[step["id"].(string)] = step
	}
	return byID
}

func actionOf(step map[string]any) map[string]any {
	return step["action"].(map[string]any)
}

func assertSwitchWire(t *testing.T, route map[string]any) {
	t.Helper()
	cases := route["cases"].([]any)
	if route["type"] != "switch" || len(cases) != 2 || cases[0].(map[string]any)["name"] != "critical" {
		t.Errorf("unexpected switch wire shape: %v", route)
	}
	if _, named := cases[1].(map[string]any)["name"]; named {
		t.Errorf("an unnamed case must omit name: %v", cases[1])
	}
}

func assertChangeStateWire(t *testing.T, status, verify map[string]any) {
	t.Helper()
	if status["type"] != "change_state_action" || status["action_type"] != float64(44) ||
		!reflect.DeepEqual(status["params"], map[string]any{"status": "in_progress", "reason": "triaged"}) {
		t.Errorf("change status wire shape: %v", status)
	}
	verifyParams, _ := verify["params"].(map[string]any)
	if verify["action_type"] != float64(45) || len(verifyParams) != 0 {
		t.Errorf("verify wire shape: %v", verify)
	}
}

func assertLlmWire(t *testing.T, llm map[string]any) {
	t.Helper()
	options := llm["options"].([]any)
	if llm["type"] != "llm_condition" || llm["prompt"] != "Is this exploitable?" || len(options) != 2 {
		t.Fatalf("llm wire shape: %v", llm)
	}
	if _, described := options[1].(map[string]any)["description"]; described {
		t.Errorf("an option without description must omit it: %v", options[1])
	}
}

func TestBranchingStepsToleratesNullsInResponses(t *testing.T) {
	body := `{"start":"route","steps":[
		{"id":"route","name":null,"next":null,"action":{"type":"switch","cases":[{"query":` + testQuery + `,"next":"end","name":null}],"default":"end"}},
		{"id":"end","name":null,"next":null,"action":{"type":"end"}}]}`
	out := roundTripBranching(t, []byte(body))
	if out[0].Switch == nil || !out[0].Switch.Cases[0].Name.IsNull() {
		t.Errorf("a null case name must decode to null: %+v", out[0].Switch)
	}
}

func TestBranchingGraphValidation(t *testing.T) {
	steps := []graphStep{
		{ID: "route", Kind: kindSwitch, Targets: []graphTarget{{"switch.cases[0].next", "ask"}, {"switch.default", "end"}}},
		{ID: "ask", Kind: kindLlmCondition, Targets: []graphTarget{{"llm_condition.options[0].next", "end"}, {"llm_condition.default", "end"}}},
		{ID: "end", Kind: kindEnd},
	}
	if problems := validateGraph("route", steps); len(problems) != 0 {
		t.Fatalf("unexpected problems: %v", problems)
	}

	cases := map[string]func([]graphStep){
		"switch step \"route\" must not set `next`":      func(s []graphStep) { s[0].NextSet, s[0].Next = true, "end" },
		"llm_condition step \"ask\" must not set `next`": func(s []graphStep) { s[1].NextSet, s[1].Next = true, "end" },
		"unknown step id \"gone\"":                       func(s []graphStep) { s[0].Targets[0].ID = "gone" },
		"is not reachable from start":                    func(s []graphStep) { s[0].Targets[0].ID = "end" },
		"must not contain a cycle":                       func(s []graphStep) { s[1].Targets[0].ID = "route" },
	}
	for want, mutate := range cases {
		t.Run(want, func(t *testing.T) {
			copied := make([]graphStep, len(steps))
			for i, s := range steps {
				s.Targets = append([]graphTarget(nil), s.Targets...)
				copied[i] = s
			}
			mutate(copied)
			var messages []string
			for _, p := range validateGraph("route", copied) {
				messages = append(messages, p.Message)
			}
			if !strings.Contains(strings.Join(messages, "|"), want) {
				t.Errorf("want a problem containing %q, got %v", want, messages)
			}
		})
	}
}

func TestLlmOptionNameProblems(t *testing.T) {
	cases := []struct {
		want  string
		names []string
	}{
		{"", []string{"a", "b"}},
		{"is reserved", []string{"a", " none of the ABOVE "}},
		{"must be unique", []string{"a", "A"}},
		{"must not be empty", []string{"a", "  "}},
	}
	for _, tc := range cases {
		problem := llmOptionNameProblem(tc.names)
		if (tc.want == "") != (problem == "") || !strings.Contains(problem, tc.want) {
			t.Errorf("names %q: problem %q, want containing %q", tc.names, problem, tc.want)
		}
	}
}

func roundTripBranching(t *testing.T, wire []byte) []stepModel {
	t.Helper()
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

func TestAIHintOnlyForDisabledAIFeatures(t *testing.T) {
	if got := withAIHint(errors.New(`status: 403, body: {"error_code":"ai_features_disabled"}`)); !strings.Contains(got, "AI features are not enabled") {
		t.Errorf("missing hint: %s", got)
	}
	if got := withAIHint(errors.New("status: 400")); got != "status: 400" {
		t.Errorf("unrelated error changed: %s", got)
	}
}
