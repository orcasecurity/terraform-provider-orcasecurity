package business_unit_group

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"terraform-provider-orcasecurity/orcasecurity/api_client"
	"terraform-provider-orcasecurity/orcasecurity/internal/backoff"
	"terraform-provider-orcasecurity/orcasecurity/internal/testutils"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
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

const (
	createdPath = "/api/business_units/created-1"
	attrsFalse  = "ATTRS false"
	membersP    = `MEMBERS ["p"]`
)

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
		if req.Method == http.MethodGet {
			return testutils.JSONResponse(req, 200, `{"data":[]}`)
		}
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
			[]string{"MEMBERS []", attrsFalse, membersP},
		},
		"flip to empty": {
			groupUpdate{name: "g", globalFilter: &yes, flipped: true, membersChanged: true, currentMembers: []string{"a"}},
			[]string{"MEMBERS []", "ATTRS true"},
		},
		"flip of an empty group with members added": {
			groupUpdate{name: "g", globalFilter: &no, flipped: true, membersChanged: true, plannedMembers: []string{"p"}},
			[]string{attrsFalse, membersP},
		},
		"members only": {
			groupUpdate{name: "g", membersChanged: true, currentMembers: []string{"a"}, plannedMembers: []string{"p"}},
			[]string{membersP},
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
	no, yes := false, true
	flip := groupUpdate{name: "g", priorName: "g", priorGlobal: &yes, globalFilter: &no, flipped: true, membersChanged: true, currentMembers: []string{"a", "b"}, plannedMembers: []string{"p"}}
	restored := []string{`MEMBERS []`, attrsFalse, `MEMBERS ["a","b"]`}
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
		"final members rejected rolls the group back": {
			func(isMembers bool, body string) bool { return isMembers && strings.Contains(body, `"p"`) },
			[]string{`MEMBERS []`, attrsFalse, membersP, "ATTRS true", `MEMBERS ["a","b"]`}, "rolled back to its previous global_filter and members",
		},
		"rollback attributes rejected keeps the new global_filter": {
			func(isMembers bool, body string) bool {
				return isMembers && strings.Contains(body, `"p"`) || !isMembers && strings.Contains(body, `"global_filter":true`)
			},
			[]string{`MEMBERS []`, attrsFalse, membersP, "ATTRS true"}, "still has its new global_filter (global_filter false); these members are detached: a, b. Run terraform refresh or plan",
		},
		"rollback reattach rejected restores the attributes": {
			func(isMembers bool, body string) bool {
				return isMembers && (strings.Contains(body, `"p"`) || strings.Contains(body, `"a"`))
			},
			[]string{`MEMBERS []`, attrsFalse, membersP, "ATTRS true", `MEMBERS ["a","b"]`}, "rolled back the group's previous global_filter, but these members are detached: a, b. Run terraform refresh",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			client, got := recordingClient(t, tc.reject)
			assertFlip(t, flip.apply(client, "g1"), got, tc.want, tc.errText)
		})
	}
}

func TestFailedFlipOfAnEmptyGroupRollsBackTheAttributes(t *testing.T) {
	no, yes := false, true
	flip := groupUpdate{name: "g", priorName: "g", priorGlobal: &yes, globalFilter: &no, flipped: true, membersChanged: true, plannedMembers: []string{"p"}}
	client, got := recordingClient(t, func(isMembers bool, _ string) bool { return isMembers })
	err := flip.apply(client, "g1")
	assertFlip(t, err, got, []string{attrsFalse, membersP, "ATTRS true"}, "rolled back to its previous global_filter: ")
	if err != nil && strings.Contains(err.Error(), "members:") {
		t.Errorf("an empty group has no members to mention: %v", err)
	}
}

func TestRollbackSendsTheNameOnlyWhenItChanged(t *testing.T) {
	yes, no := true, false
	flip := groupUpdate{name: "new", priorName: "old", priorGlobal: &yes, globalFilter: &no, nameChanged: true, flipped: true, membersChanged: true, plannedMembers: []string{"p"}}
	var bodies []string
	client := testutils.NewStubAPIClient(func(req *http.Request) *http.Response {
		_, isMembers, body := recordCall(req)
		bodies = append(bodies, body)
		if isMembers {
			return testutils.JSONResponse(req, 400, `{"message":"rejected"}`)
		}
		return testutils.JSONResponse(req, 200, groupResponse)
	})
	if err := flip.apply(client, "g1"); err == nil || !strings.Contains(err.Error(), "rolled back to its previous name and global_filter: ") {
		t.Errorf("error = %v", err)
	}
	if len(bodies) != 3 || !strings.Contains(bodies[2], `"name":"old"`) || !strings.Contains(bodies[2], `"global_filter":true`) {
		t.Errorf("bodies = %v", bodies)
	}
	flip.nameChanged = false
	bodies = nil
	if err := flip.apply(client, "g1"); err == nil || !strings.Contains(err.Error(), "rolled back to its previous global_filter: ") {
		t.Errorf("error = %v", err)
	}
	if len(bodies) != 3 || strings.Contains(bodies[2], `"name"`) {
		t.Errorf("name must not be sent when it did not change: %v", bodies)
	}
}

func createWithReadFailure(t *testing.T, failing func(req *http.Request) *http.Response) (resource.CreateResponse, []time.Duration, *int) {
	t.Helper()
	slept := backoff.FastForTest(t)
	var reads int
	client := testutils.NewStubAPIClient(func(req *http.Request) *http.Response {
		if req.Method == http.MethodPost {
			return testutils.JSONResponse(req, 201, `{"data":{"id":"created-1","name":"g","bu_type":"filter_group","global_filter":true}}`)
		}
		if req.URL.Path == createdPath {
			reads++
		}
		if resp := failing(req); resp != nil {
			return resp
		}
		if req.URL.Path == createdPath {
			return testutils.JSONResponse(req, 200, `{"data":{"id":"created-1","name":"g","bu_type":"filter_group","global_filter":true}}`)
		}
		return testutils.JSONResponse(req, 200, `{"data":[]}`)
	})
	r := &businessUnitGroupResource{apiClient: client}
	plan, _, state := planFor(t, r, &businessUnitGroupModel{
		ID: types.StringUnknown(), Name: types.StringValue("g"), GlobalFilter: types.BoolUnknown(), AttachedBusinessUnits: types.SetUnknown(types.StringType),
	})
	resp := resource.CreateResponse{State: state}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)
	return resp, slept(), &reads
}

func assertCreatedIDKept(t *testing.T, resp resource.CreateResponse) {
	t.Helper()
	if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics[len(resp.Diagnostics)-1].Detail(), "created-1") {
		t.Fatalf("the error must name the created ID: %v", resp.Diagnostics)
	}
	var saved businessUnitGroupModel
	if diags := resp.State.Get(context.Background(), &saved); diags.HasError() || saved.ID.ValueString() != "created-1" || saved.GlobalFilter.IsUnknown() || saved.AttachedBusinessUnits.IsUnknown() {
		t.Errorf("the state must hold the created ID and no unknown values: %+v, %v", saved, diags)
	}
}

func TestCreateKeepsTheCreatedIDWhenItCannotBeReadBack(t *testing.T) {
	resp, slept, reads := createWithReadFailure(t, func(req *http.Request) *http.Response {
		if req.URL.Path == createdPath {
			return testutils.JSONResponse(req, 404, `{"message":"not found"}`)
		}
		return nil
	})
	assertCreatedIDKept(t, resp)
	if *reads != len(readAfterCreateDelays) || !reflect.DeepEqual(slept, readAfterCreateDelays) {
		t.Errorf("reads = %d, waits = %v, want %d reads waiting %v", *reads, slept, len(readAfterCreateDelays), readAfterCreateDelays)
	}
}

func TestCreateKeepsTheCreatedIDWhenReadingFailsWithAServerError(t *testing.T) {
	resp, _, reads := createWithReadFailure(t, func(req *http.Request) *http.Response {
		if req.URL.Path == createdPath {
			return testutils.JSONResponse(req, 500, `{"message":"boom"}`)
		}
		return nil
	})
	assertCreatedIDKept(t, resp)
	if *reads != 1 {
		t.Errorf("a read error must not be retried, got %d reads", *reads)
	}
}

func TestCreateKeepsTheCreatedIDWhenListingMembersFails(t *testing.T) {
	resp, _, _ := createWithReadFailure(t, func(req *http.Request) *http.Response {
		if req.URL.Path == "/api/business_units" && req.Method == http.MethodGet && req.URL.Query().Get("start_at_index") == "0" && req.URL.Query().Get("search") == "" {
			return testutils.JSONResponse(req, 503, `{"message":"down"}`)
		}
		return nil
	})
	assertCreatedIDKept(t, resp)
}

func TestRollbackLeavesMembersThatMovedToAnotherGroup(t *testing.T) {
	no, yes := false, true
	flip := groupUpdate{name: "g", priorName: "g", priorGlobal: &yes, globalFilter: &no, flipped: true, membersChanged: true, currentMembers: []string{"a", "b"}, plannedMembers: []string{"p"}}
	var sent []string
	client := testutils.NewStubAPIClient(func(req *http.Request) *http.Response {
		if req.Method == http.MethodGet {
			return testutils.JSONResponse(req, 200, testutils.FirstPageOnly(req, `{"data":[{"id":"a","parent_group":"other"},{"id":"b"}]}`))
		}
		call, isMembers, body := recordCall(req)
		sent = append(sent, call)
		if isMembers && strings.Contains(body, `"p"`) {
			return testutils.JSONResponse(req, 400, `{"message":"rejected"}`)
		}
		return testutils.JSONResponse(req, 200, groupResponse)
	})
	err := flip.apply(client, "g1")
	if err == nil || !strings.Contains(err.Error(), "left there: a") {
		t.Errorf("error = %v", err)
	}
	if last := sent[len(sent)-1]; last != `MEMBERS ["b"]` {
		t.Errorf("only the member still free may be re-attached, last call = %s", last)
	}
}

func TestRollbackNamesAllMovedMembersAndNeverClaimsToRestoreThem(t *testing.T) {
	no, yes := false, true
	flip := groupUpdate{name: "g", priorName: "g", priorGlobal: &yes, globalFilter: &no, flipped: true, membersChanged: true, currentMembers: []string{"a", "b"}, plannedMembers: []string{"p"}}
	client := testutils.NewStubAPIClient(func(req *http.Request) *http.Response {
		if req.Method == http.MethodGet {
			return testutils.JSONResponse(req, 200, testutils.FirstPageOnly(req, `{"data":[{"id":"a","parent_group":"x"},{"id":"b","parent_group":"y"}]}`))
		}
		_, isMembers, body := recordCall(req)
		if isMembers && strings.Contains(body, `"p"`) {
			return testutils.JSONResponse(req, 400, `{"message":"rejected"}`)
		}
		return testutils.JSONResponse(req, 200, groupResponse)
	})
	err := flip.apply(client, "g1")
	if err == nil || !strings.Contains(err.Error(), "no members were re-attached because they moved to another group meanwhile: a, b") || strings.Contains(err.Error(), "and members") {
		t.Errorf("error = %v", err)
	}
}

func TestRollbackWhenTheUnitListFailsKeepsTheMembersDetached(t *testing.T) {
	no, yes := false, true
	flip := groupUpdate{name: "g", priorName: "g", priorGlobal: &yes, globalFilter: &no, flipped: true, membersChanged: true, currentMembers: []string{"a", "b"}, plannedMembers: []string{"p"}}
	var memberWrites []string
	client := testutils.NewStubAPIClient(func(req *http.Request) *http.Response {
		if req.Method == http.MethodGet {
			return testutils.JSONResponse(req, 500, `{"message":"down"}`)
		}
		call, isMembers, body := recordCall(req)
		if isMembers {
			memberWrites = append(memberWrites, call)
		}
		if isMembers && strings.Contains(body, `"p"`) {
			return testutils.JSONResponse(req, 400, `{"message":"rejected"}`)
		}
		return testutils.JSONResponse(req, 200, groupResponse)
	})
	err := flip.apply(client, "g1")
	if err == nil || !strings.Contains(err.Error(), "these members are detached: a, b. Run terraform refresh") {
		t.Errorf("error = %v", err)
	}
	if len(memberWrites) != 2 {
		t.Errorf("no re-attach may be attempted when the list fails, member writes = %v", memberWrites)
	}
}
