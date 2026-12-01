package business_unit_group

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"terraform-provider-orcasecurity/orcasecurity/api_client"
	"terraform-provider-orcasecurity/orcasecurity/internal/testutils"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const ghostID = "ghost"

const unitList = `{"data":[
	{"id":"g1","bu_type":"filter_group","global_filter":true,"parent_group":"par"},
	{"id":"par","bu_type":"filter_group","global_filter":true},
	{"id":"pm","global_filter":false},
	{"id":"gm","global_filter":true}]}`

func listClient(calls *int, status int) *api_client.APIClient {
	return testutils.NewStubAPIClient(func(req *http.Request) *http.Response {
		*calls++
		if status != http.StatusOK {
			return testutils.JSONResponse(req, status, `{"message":"nope"}`)
		}
		return testutils.JSONResponse(req, 200, testutils.FirstPageOnly(req, unitList))
	})
}

func TestIncompatibilitiesNamesMembersAndParent(t *testing.T) {
	var calls int
	result, err := incompatibilities(listClient(&calls, 200), "g1", false, []string{"pm", "gm", ghostID})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.problems) != 2 || !strings.Contains(result.problems[0], "parent group par is global (detach this group from the parent group first)") || result.problems[1] != "member gm is global" {
		t.Errorf("problems = %v", result.problems)
	}
	if !reflect.DeepEqual(result.unreadable, []string{ghostID}) {
		t.Errorf("unreadable = %v", result.unreadable)
	}
	if calls != 2 {
		t.Errorf("expected one paginated list (2 requests), got %d", calls)
	}
	if again, _ := incompatibilities(listClient(new(int), 200), "g1", true, []string{"gm"}); len(again.problems) != 0 {
		t.Errorf("compatible group reported %v", again.problems)
	}
}

func TestIncompatibilitiesForbiddenListSkipsAndServerErrorFails(t *testing.T) {
	result, err := incompatibilities(listClient(new(int), 403), "", true, []string{"m"})
	if err != nil || !reflect.DeepEqual(result.unreadable, []string{"m"}) {
		t.Errorf("403 must skip: %+v, %v", result, err)
	}
	if _, err := incompatibilities(listClient(new(int), 500), "", true, []string{"m"}); err == nil {
		t.Error("a 5xx must fail")
	}
}

func planFor(t *testing.T, r *businessUnitGroupResource, model *businessUnitGroupModel) (tfsdk.Plan, tfsdk.Config, tfsdk.State) {
	t.Helper()
	var schemaResp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	nullRaw := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)
	plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: nullRaw}
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: nullRaw}
	if model != nil {
		if diags := plan.Set(context.Background(), model); diags.HasError() {
			t.Fatal(diags)
		}
		config.Raw = plan.Raw
	}
	return plan, config, tfsdk.State{Schema: schemaResp.Schema, Raw: nullRaw}
}

func setOf(elements ...attr.Value) types.Set {
	return types.SetValueMust(types.StringType, elements)
}

func modifyPlan(t *testing.T, model *businessUnitGroupModel, status int) (diag.Diagnostics, int) {
	t.Helper()
	var calls int
	r := &businessUnitGroupResource{apiClient: listClient(&calls, status)}
	plan, config, state := planFor(t, r, model)
	req := resource.ModifyPlanRequest{Plan: plan, Config: config, State: state}
	resp := resource.ModifyPlanResponse{}
	r.ModifyPlan(context.Background(), req, &resp)
	return resp.Diagnostics, calls
}

func TestModifyPlanWarnsInsteadOfFailing(t *testing.T) {
	cases := map[string]struct {
		model     *businessUnitGroupModel
		wantCalls bool
		wantWarn  string
	}{
		"destroy":                 {nil, false, ""},
		"unknown global_filter":   {&businessUnitGroupModel{Name: types.StringValue("g"), GlobalFilter: types.BoolUnknown(), AttachedBusinessUnits: setOf(types.StringValue("pm"))}, false, ""},
		"unknown member set":      {&businessUnitGroupModel{Name: types.StringValue("g"), GlobalFilter: types.BoolValue(true), AttachedBusinessUnits: types.SetUnknown(types.StringType)}, false, ""},
		"unknown member elements": {&businessUnitGroupModel{Name: types.StringValue("g"), GlobalFilter: types.BoolValue(true), AttachedBusinessUnits: setOf(types.StringUnknown())}, false, ""},
		"incompatible member":     {&businessUnitGroupModel{Name: types.StringValue("g"), GlobalFilter: types.BoolValue(true), AttachedBusinessUnits: setOf(types.StringValue("pm"))}, true, "member pm is private"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			diags, calls := modifyPlan(t, tc.model, 200)
			if diags.HasError() {
				t.Fatalf("ModifyPlan must never error: %v", diags)
			}
			if (calls > 0) != tc.wantCalls {
				t.Errorf("calls = %d, wantCalls %t", calls, tc.wantCalls)
			}
			if tc.wantWarn == "" && len(diags) != 0 || tc.wantWarn != "" && (len(diags) == 0 || !strings.Contains(diags[0].Detail(), tc.wantWarn)) {
				t.Errorf("diags = %v, want warning containing %q", diags, tc.wantWarn)
			}
		})
	}
}

func TestModifyPlanServerErrorOnlyWarns(t *testing.T) {
	model := &businessUnitGroupModel{Name: types.StringValue("g"), GlobalFilter: types.BoolValue(true), AttachedBusinessUnits: setOf(types.StringValue("pm"))}
	diags, _ := modifyPlan(t, model, 500)
	if diags.HasError() || diags.WarningsCount() != 1 {
		t.Errorf("diags = %v", diags)
	}
}

func TestPreflightErrorsBeforeAnyWrite(t *testing.T) {
	var writes int
	client := testutils.NewStubAPIClient(func(req *http.Request) *http.Response {
		if req.Method != http.MethodGet {
			writes++
		}
		return testutils.JSONResponse(req, 200, testutils.FirstPageOnly(req, unitList))
	})
	r := &businessUnitGroupResource{apiClient: client}
	var diags diag.Diagnostics
	if r.preflight("g1", false, []string{"gm"}, true, &diags) || !diags.HasError() {
		t.Fatalf("an incompatible member must fail the pre-write check: %v", diags)
	}
	if writes != 0 {
		t.Errorf("no write may happen before the check passes, got %d", writes)
	}
	var create diag.Diagnostics
	if r.preflight("", false, []string{"gm"}, false, &create) || !strings.Contains(create[0].Detail(), "Nothing was changed") {
		t.Errorf("create path must also fail before writing: %v", create)
	}
}

func TestModifyPlanUnchangedMakesNoCalls(t *testing.T) {
	var calls int
	r := &businessUnitGroupResource{apiClient: listClient(&calls, 200)}
	model := &businessUnitGroupModel{ID: types.StringValue("g1"), Name: types.StringValue("g"), GlobalFilter: types.BoolValue(true), AttachedBusinessUnits: setOf(types.StringValue("gm"))}
	plan, config, state := planFor(t, r, model)
	if diags := state.Set(context.Background(), model); diags.HasError() {
		t.Fatal(diags)
	}
	resp := resource.ModifyPlanResponse{}
	r.ModifyPlan(context.Background(), resource.ModifyPlanRequest{Plan: plan, Config: config, State: state}, &resp)
	if calls != 0 || len(resp.Diagnostics) != 0 {
		t.Errorf("calls = %d, diags = %v", calls, resp.Diagnostics)
	}
}

func writeCountingResource(status int, writes *int) *businessUnitGroupResource {
	return writeCountingResourceWith(status, unitList, writes)
}

func writeCountingResourceWith(status int, body string, writes *int) *businessUnitGroupResource {
	return &businessUnitGroupResource{apiClient: testutils.NewStubAPIClient(func(req *http.Request) *http.Response {
		if req.Method != http.MethodGet {
			*writes++
		}
		if status != http.StatusOK {
			return testutils.JSONResponse(req, status, `{"message":"nope"}`)
		}
		return testutils.JSONResponse(req, 200, testutils.FirstPageOnly(req, body))
	})}
}

func TestPreflightStrictRefusesUnverifiableMembers(t *testing.T) {
	cases := map[string]struct {
		status  int
		members []string
	}{
		"flip with a member that is not listed": {200, []string{"gm", ghostID}},
		"flip with an unreadable list":          {403, []string{"gm"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var writes int
			var diags diag.Diagnostics
			if writeCountingResource(tc.status, &writes).preflight("g1", true, tc.members, true, &diags) || !diags.HasError() {
				t.Fatalf("a flip must stop when members cannot be verified: %v", diags)
			}
			if !strings.Contains(diags[0].Detail(), "not found or not visible to this token. Nothing was changed.") || writes != 0 {
				t.Errorf("detail = %q, writes = %d", diags[0].Detail(), writes)
			}
		})
	}
}

func TestPreflightNonStrictWarnsAndProceeds(t *testing.T) {
	var writes int
	var diags diag.Diagnostics
	if !writeCountingResource(200, &writes).preflight("g1", true, []string{"gm", ghostID}, false, &diags) || diags.HasError() || diags.WarningsCount() != 1 {
		t.Errorf("member-only change must warn and proceed: %v", diags)
	}
	var forbidden diag.Diagnostics
	if !writeCountingResource(403, &writes).preflight("g1", true, []string{"gm"}, false, &forbidden) || forbidden.WarningsCount() != 2 {
		t.Errorf("a 403 must warn for the members and for the parent check: %v", forbidden)
	}
}

func TestPreflightStrictRefusesIncompleteHierarchy(t *testing.T) {
	cases := map[string]string{
		"member without global_filter": `{"data":[{"id":"g1","global_filter":true},{"id":"m"}]}`,
		"parent without global_filter": `{"data":[{"id":"g1","global_filter":true,"parent_group":"par"},{"id":"par"},{"id":"m","global_filter":true}]}`,
		"parent not listed":            `{"data":[{"id":"g1","global_filter":true,"parent_group":"par"},{"id":"m","global_filter":true}]}`,
		"group itself not visible":     `{"data":[{"id":"m","global_filter":true}]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			var writes int
			var diags diag.Diagnostics
			if writeCountingResourceWith(200, body, &writes).preflight("g1", true, []string{"m"}, true, &diags) || !diags.HasError() {
				t.Fatalf("a flip must stop when the hierarchy cannot be verified: %v", diags)
			}
			if writes != 0 {
				t.Errorf("writes = %d", writes)
			}
			var warned diag.Diagnostics
			if !writeCountingResourceWith(200, body, &writes).preflight("g1", true, []string{"m"}, false, &warned) || warned.HasError() || warned.WarningsCount() == 0 {
				t.Errorf("a member-only change must warn and proceed: %v", warned)
			}
		})
	}
}

func TestPreflightNamesTheGroupWhenItIsNotVisible(t *testing.T) {
	var writes int
	var diags diag.Diagnostics
	body := `{"data":[{"id":"m","global_filter":true}]}`
	writeCountingResourceWith(200, body, &writes).preflight("g1", true, []string{"m"}, true, &diags)
	if !diags.HasError() || !strings.Contains(diags[0].Detail(), "the group itself") || strings.Contains(diags[0].Detail(), "parent group") {
		t.Errorf("diags = %v", diags)
	}
}
