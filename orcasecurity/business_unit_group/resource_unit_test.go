package business_unit_group

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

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
			var got []string
			client := testutils.NewStubAPIClient(func(req *http.Request) *http.Response {
				body, _ := io.ReadAll(req.Body)
				var p map[string]json.RawMessage
				_ = json.Unmarshal(body, &p)
				if req.Method != http.MethodPatch {
					t.Errorf("unexpected method %s", req.Method)
				}
				if members, ok := p["attached_business_units"]; ok {
					got = append(got, "MEMBERS "+string(members))
				} else if gf, ok := p["global_filter"]; ok {
					got = append(got, "ATTRS "+string(gf))
				} else {
					got = append(got, "ATTRS <nil>")
				}
				return testutils.JSONResponse(req, 200, `{"data":{"id":"g1","name":"g","bu_type":"filter_group"}}`)
			})
			if err := tc.step.apply(client, "g1"); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("calls = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestUpdateMemberRejectionNamesGlobalFilterRule(t *testing.T) {
	no := false
	client := testutils.NewStubAPIClient(func(req *http.Request) *http.Response {
		if body, _ := io.ReadAll(req.Body); strings.Contains(string(body), "attached_business_units") {
			return testutils.JSONResponse(req, 400, `{"message":"cannot mix global and private business units"}`)
		}
		return testutils.JSONResponse(req, 200, `{"data":{"id":"g1","name":"g","bu_type":"filter_group"}}`)
	})
	err := groupUpdate{name: "g", globalFilter: &no, flipped: true, membersChanged: true, plannedMembers: []string{"p"}}.apply(client, "g1")
	if err == nil || !strings.Contains(err.Error(), "same global_filter as the group") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestFailedFlipRestoresOrNamesDetachedMembers(t *testing.T) {
	no := false
	flip := groupUpdate{name: "g", globalFilter: &no, flipped: true, membersChanged: true, currentMembers: []string{"a", "b"}, plannedMembers: []string{"p"}}
	cases := map[string]struct {
		reject  func(isMembers bool, body string) bool
		want    []string
		errText string
	}{
		"attribute update rejected restores members": {
			reject:  func(isMembers bool, _ string) bool { return !isMembers },
			want:    []string{`MEMBERS []`, `ATTRS false`, `MEMBERS ["a","b"]`},
			errText: "previous members were restored",
		},
		"attribute update and restore rejected lists members": {
			reject:  func(isMembers bool, body string) bool { return !isMembers || strings.Contains(body, `"a"`) },
			want:    []string{`MEMBERS []`, `ATTRS false`, `MEMBERS ["a","b"]`},
			errText: "detached, re-add them with attached_business_units: a, b",
		},
		"final members rejected lists detached members": {
			reject:  func(isMembers bool, body string) bool { return isMembers && strings.Contains(body, `"p"`) },
			want:    []string{`MEMBERS []`, `ATTRS false`, `MEMBERS ["p"]`},
			errText: "These members are detached: a, b. Set attached_business_units",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var got []string
			client := testutils.NewStubAPIClient(func(req *http.Request) *http.Response {
				raw, _ := io.ReadAll(req.Body)
				var p map[string]json.RawMessage
				_ = json.Unmarshal(raw, &p)
				members, isMembers := p["attached_business_units"]
				if isMembers {
					got = append(got, "MEMBERS "+string(members))
				} else {
					got = append(got, "ATTRS "+string(p["global_filter"]))
				}
				if tc.reject(isMembers, string(raw)) {
					return testutils.JSONResponse(req, 400, `{"message":"rejected"}`)
				}
				return testutils.JSONResponse(req, 200, `{"data":{"id":"g1","name":"g","bu_type":"filter_group"}}`)
			})
			err := flip.apply(client, "g1")
			if err == nil || !strings.Contains(err.Error(), tc.errText) {
				t.Errorf("error = %v, want it to contain %q", err, tc.errText)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("calls = %v, want %v", got, tc.want)
			}
		})
	}
}
