package workflow

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestStepFieldPathBuildsNestedListPaths(t *testing.T) {
	base := path.Root(stepsAttr).AtListIndex(2)
	cases := map[string]path.Path{
		"next":                 base.AtName("next"),
		"condition.case.next":  base.AtName("condition").AtName("case").AtName("next"),
		"switch.cases[1].next": base.AtName("switch").AtName("cases").AtListIndex(1).AtName("next"),
	}
	for field, want := range cases {
		if got := stepFieldPath(base, field); !got.Equal(want) {
			t.Errorf("%s: got %s, want %s", field, got, want)
		}
	}
}

func TestCycleOnBranchNamesTheBranchField(t *testing.T) {
	steps := []graphStep{
		{ID: "a", Kind: kindCondition, Targets: []graphTarget{{"condition.case.next", "a"}, {"condition.default", "end"}}},
		{ID: "end", Kind: kindEnd},
	}
	problems := validateGraph("a", steps)
	if len(problems) != 1 || problems[0].Field != "condition.case.next" {
		t.Errorf("problems = %+v", problems)
	}
}

func TestTriggerChangedIgnoresWhitespace(t *testing.T) {
	a := &triggerModel{SonarQuery: jsontypes.NewNormalizedValue(`{"type":"object_set","models":["Alert"]}`)}
	b := &triggerModel{SonarQuery: jsontypes.NewNormalizedValue(`{ "models": ["Alert"], "type": "object_set" }`)}
	if triggerChanged(a, b) {
		t.Error("whitespace and key order must not count as a trigger change")
	}
	c := &triggerModel{SonarQuery: jsontypes.NewNormalizedValue(`{"type":"object_set","models":["Vulnerability"]}`)}
	if !triggerChanged(a, c) {
		t.Error("a different query must count as a change")
	}
}

func TestEndTimeValidator(t *testing.T) {
	for value, wantErr := range map[string]bool{"": false, "2030-01-31T23:59:59Z": false, "2030-01-31T23:59:59+02:00": false, "2030-01-31": true} {
		resp := &validator.StringResponse{}
		rfc3339OrEmpty{}.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("end_time"), ConfigValue: types.StringValue(value)}, resp)
		if resp.Diagnostics.HasError() != wantErr {
			t.Errorf("%q: error=%v, want %v", value, resp.Diagnostics.HasError(), wantErr)
		}
	}
}

func TestVersionIsUnknownWhenSiemTokenIsUnknown(t *testing.T) {
	ctx := context.Background()
	var schemaResp resource.SchemaResponse
	(&workflowResource{}).Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	model := func(token types.String) workflowModel {
		return workflowModel{
			ID: str("w"), Name: str("n"), Description: types.StringNull(), Status: str("enabled"),
			BusinessUnits: types.SetNull(types.StringType), EndTime: types.StringNull(), Priority: types.Int64Null(),
			Version: types.Int64Value(3), OrganizationID: str("o"), ApplyOnExisting: types.BoolNull(),
			Trigger: &triggerModel{SonarQuery: jsontypes.NewNormalizedValue(`{"type":"object_set"}`)},
			Start:   str("notify"), SiemToken: token, Steps: steps(),
		}
	}
	for name, tc := range map[string]struct {
		token types.String
		want  types.Int64
	}{
		"unknown token": {types.StringUnknown(), types.Int64Unknown()},
		"same token":    {str("x"), types.Int64Value(3)},
	} {
		state := tfsdk.State{Schema: schemaResp.Schema}
		plan := tfsdk.Plan{Schema: schemaResp.Schema}
		if d := state.Set(ctx, model(str("x"))); d.HasError() {
			t.Fatal(d)
		}
		if d := plan.Set(ctx, model(tc.token)); d.HasError() {
			t.Fatal(d)
		}
		resp := &planmodifier.Int64Response{PlanValue: types.Int64Unknown()}
		versionUnlessDefinitionChanges{}.PlanModifyInt64(ctx, planmodifier.Int64Request{
			Plan: plan, State: state, StateValue: types.Int64Value(3), PlanValue: types.Int64Unknown(),
		}, resp)
		if resp.Diagnostics.HasError() || !resp.PlanValue.Equal(tc.want) {
			t.Errorf("%s: version = %s, want %s (%v)", name, resp.PlanValue, tc.want, resp.Diagnostics)
		}
	}
}
