package business_unit_group

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"terraform-provider-orcasecurity/orcasecurity/api_client"
	"terraform-provider-orcasecurity/orcasecurity/internal/testutils"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func TestSchemaMembersAreOptionalComputedSet(t *testing.T) {
	var resp resource.SchemaResponse
	NewBusinessUnitGroupResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	attr, ok := resp.Schema.Attributes["attached_business_units"].(schema.SetAttribute)
	if !ok || !attr.Optional || !attr.Computed || len(attr.PlanModifiers) == 0 {
		t.Fatalf("attached_business_units must be an Optional+Computed set with UseStateForUnknown: %+v", attr)
	}
}

func TestRefreshPopulatesEveryAttributeFromTheAPI(t *testing.T) {
	r := &businessUnitGroupResource{apiClient: testutils.NewStubAPIClient(func(req *http.Request) *http.Response {
		if req.URL.Path == "/api/business_units/g1" {
			return testutils.JSONResponse(req, 200, `{"data":{"id":"g1","name":"grp","bu_type":"filter_group","global_filter":false}}`)
		}
		return testutils.JSONResponse(req, 200, testutils.FirstPageOnly(req, `{"data":[{"id":"b","parent_group":"g1"},{"id":"a","parent_group":"g1"},{"id":"c","parent_group":null}]}`))
	})}
	var model businessUnitGroupModel
	found, diags := r.refresh(context.Background(), &model, "g1")
	if !found || diags.HasError() {
		t.Fatalf("found=%v diags=%v", found, diags)
	}
	if model.ID.ValueString() != "g1" || model.Name.ValueString() != "grp" || model.GlobalFilter.ValueBool() || len(model.AttachedBusinessUnits.Elements()) != 2 {
		t.Errorf("unexpected model: %+v", model)
	}
}

func TestRefreshRejectsNonGroup(t *testing.T) {
	r := &businessUnitGroupResource{apiClient: testutils.NewStubAPIClient(func(req *http.Request) *http.Response {
		return testutils.JSONResponse(req, 200, `{"data":{"id":"x","name":"bu","bu_type":"combined_filter"}}`)
	})}
	var model businessUnitGroupModel
	if found, diags := r.refresh(context.Background(), &model, "x"); found || !diags.HasError() {
		t.Fatalf("expected an error for a non-group, found=%v", found)
	}
}

const groupResponse = `{"data":{"id":"g1","name":"g","bu_type":"filter_group"}}`

func recordCall(req *http.Request) (call string, isMembers bool, body string) {
	raw, _ := io.ReadAll(req.Body)
	var p map[string]json.RawMessage
	_ = json.Unmarshal(raw, &p)
	if members, ok := p["attached_business_units"]; ok {
		return "MEMBERS " + string(members), true, string(raw)
	}
	if gf, ok := p["global_filter"]; ok {
		return "ATTRS " + string(gf), false, string(raw)
	}
	return "ATTRS <nil>", false, string(raw)
}

func recordingClient(t *testing.T, reject func(isMembers bool, body string) bool) (*api_client.APIClient, *[]string) {
	t.Helper()
	var calls []string
	client := testutils.NewStubAPIClient(func(req *http.Request) *http.Response {
		if req.Method != http.MethodPatch {
			t.Errorf("unexpected method %s", req.Method)
		}
		call, isMembers, body := recordCall(req)
		calls = append(calls, call)
		if reject != nil && reject(isMembers, body) {
			return testutils.JSONResponse(req, 400, `{"message":"rejected"}`)
		}
		return testutils.JSONResponse(req, 200, groupResponse)
	})
	return client, &calls
}

func assertFlip(t *testing.T, err error, got *[]string, wantCalls []string, errText string) {
	t.Helper()
	if errText == "" && err != nil {
		t.Fatal(err)
	}
	if errText != "" && (err == nil || !strings.Contains(err.Error(), errText)) {
		t.Errorf("error = %v, want it to contain %q", err, errText)
	}
	if !reflect.DeepEqual(*got, wantCalls) {
		t.Errorf("calls = %v, want %v", *got, wantCalls)
	}
}

func TestUpdateOrderOnGlobalFilterFlip(t *testing.T) {
	no, yes := false, true
	cases := map[string]struct {
		step groupUpdate
		want []string
	}{
		"flip with member swap": {
			groupUpdate{name: "g", globalFilter: &no, flipped: true, membersChanged: true, currentMembers: []string{"a"}, plannedMembers: []string{"p"}},
			[]string{"MEMBERS []", "ATTRS false", `MEMBERS ["p"]`},
		},
		"flip to empty": {
			groupUpdate{name: "g", globalFilter: &yes, flipped: true, membersChanged: true, currentMembers: []string{"a"}},
			[]string{"MEMBERS []", "ATTRS true"},
		},
		"flip of an empty group with members added": {
			groupUpdate{name: "g", globalFilter: &no, flipped: true, membersChanged: true, plannedMembers: []string{"p"}},
			[]string{"ATTRS false", `MEMBERS ["p"]`},
		},
		"members only": {
			groupUpdate{name: "g", membersChanged: true, currentMembers: []string{"a"}, plannedMembers: []string{"p"}},
			[]string{`MEMBERS ["p"]`},
		},
		"rename only": {
			groupUpdate{name: "g", nameChanged: true, currentMembers: []string{"a"}, plannedMembers: []string{"a"}},
			[]string{"ATTRS <nil>"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			client, got := recordingClient(t, nil)
			assertFlip(t, tc.step.apply(client, "g1"), got, tc.want, "")
		})
	}
}

func TestFailedFlipRestoresOrNamesDetachedMembers(t *testing.T) {
	no := false
	flip := groupUpdate{name: "g", globalFilter: &no, flipped: true, membersChanged: true, currentMembers: []string{"a", "b"}, plannedMembers: []string{"p"}}
	restored := []string{`MEMBERS []`, `ATTRS false`, `MEMBERS ["a","b"]`}
	cases := map[string]struct {
		reject  func(isMembers bool, body string) bool
		want    []string
		errText string
	}{
		"attribute update rejected restores members": {
			func(isMembers bool, _ string) bool { return !isMembers },
			restored, "previous members were restored",
		},
		"attribute update and restore rejected lists members": {
			func(isMembers bool, body string) bool { return !isMembers || strings.Contains(body, `"a"`) },
			restored, "may already be the new value. These members are detached: a, b. Run terraform plan",
		},
		"final members rejected lists detached members": {
			func(isMembers bool, body string) bool { return isMembers && strings.Contains(body, `"p"`) },
			[]string{`MEMBERS []`, `ATTRS false`, `MEMBERS ["p"]`}, "same global_filter as the group. These members are detached: a, b. Set attached_business_units",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			client, got := recordingClient(t, tc.reject)
			assertFlip(t, flip.apply(client, "g1"), got, tc.want, tc.errText)
		})
	}
}

func TestIncompatibilitiesNamesMembersAndParent(t *testing.T) {
	client := testutils.NewStubAPIClient(func(req *http.Request) *http.Response {
		bodies := map[string]string{
			"/api/business_units/g1":  `{"data":{"id":"g1","bu_type":"filter_group","global_filter":true,"parent_group":"par"}}`,
			"/api/business_units/par": `{"data":{"id":"par","bu_type":"filter_group","global_filter":true}}`,
			"/api/business_units/pm":  `{"data":{"id":"pm","global_filter":false}}`,
			"/api/business_units/gm":  `{"data":{"id":"gm","global_filter":true}}`,
		}
		return testutils.JSONResponse(req, 200, bodies[req.URL.Path])
	})
	problems, err := incompatibilities(client, "g1", false, []string{"pm", "gm"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"its parent group par is global", "member gm is global"}
	if !reflect.DeepEqual(problems, want) {
		t.Errorf("problems = %v, want %v", problems, want)
	}
	if problems, _ := incompatibilities(client, "g1", true, []string{"gm"}); len(problems) != 0 {
		t.Errorf("compatible group reported %v", problems)
	}
	if msg := incompatibilityError(false, want); !strings.Contains(msg, "Nothing was changed") {
		t.Errorf("unexpected message: %s", msg)
	}
}
