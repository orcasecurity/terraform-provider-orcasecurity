package api_client

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const groupID = "11111111-aaaa-4bbb-8ccc-222222222222"

func TestBusinessUnitGroupCreateOpSendsFilterGroup(t *testing.T) {
	client := businessUnitClient(t, func(req *http.Request) *http.Response {
		if req.Method != "POST" || req.URL.Path != "/api/business_units" {
			t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
		}
		body, _ := io.ReadAll(req.Body)
		var payload map[string]json.RawMessage
		_ = json.Unmarshal(body, &payload)
		if string(payload["bu_type"]) != `"filter_group"` || string(payload["attached_business_units"]) != `["m1","m2"]` {
			t.Errorf("unexpected payload: %s", body)
		}
		if string(payload["global_filter"]) != `true` {
			t.Errorf("global_filter missing: %s", body)
		}
		return jsonResponse(201, `{"status":"success","data":{"id":"`+groupID+`","name":"g","bu_type":"filter_group","global_filter":true}}`)
	})
	yes := true
	op := client.BusinessUnitGroupCreateOp(BusinessUnitGroup{Name: "g", GlobalFilter: &yes, AttachedBusinessUnits: []string{"m1", "m2"}})
	got, err := op.Create()
	if err != nil || got.ID != groupID {
		t.Fatalf("unexpected result: %+v, %v", got, err)
	}
}

func TestGetBusinessUnitGroupNotFound(t *testing.T) {
	client := businessUnitClient(t, func(req *http.Request) *http.Response {
		return jsonResponse(404, `{"status":"failure"}`)
	})
	got, err := client.GetBusinessUnitGroup("x")
	if err != nil || got != nil {
		t.Fatalf("expected nil, nil; got %+v, %v", got, err)
	}
}

func TestListBusinessUnitGroupMemberIDs(t *testing.T) {
	client := businessUnitClient(t, func(req *http.Request) *http.Response {
		if req.URL.Query().Get("start_at_index") != "0" {
			return jsonResponse(200, `{"data":[]}`)
		}
		return jsonResponse(200, `{"data":[
			{"id":"m1","parent_group":"`+groupID+`"},
			{"id":"m2","parent_group":"other"},
			{"id":"m3","parent_group":null},
			{"id":"m4","parent_group":"`+groupID+`"}]}`)
	})
	got, err := client.ListBusinessUnitGroupMemberIDs(groupID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"m1", "m4"}) {
		t.Errorf("unexpected members: %v", got)
	}
}

func TestUpdateBusinessUnitGroupPatchesAttributesAndMembers(t *testing.T) {
	var seen []string
	client := businessUnitClient(t, func(req *http.Request) *http.Response {
		body, _ := io.ReadAll(req.Body)
		seen = append(seen, req.Method+" "+req.URL.Path+" "+string(body))
		return jsonResponse(200, `{"data":{"id":"`+groupID+`","name":"n","bu_type":"filter_group"}}`)
	})
	no := false
	if _, err := client.UpdateBusinessUnitGroup(groupID, BusinessUnitGroup{Name: "n", GlobalFilter: &no}); err != nil {
		t.Fatal(err)
	}
	if err := client.SetBusinessUnitGroupMembers(groupID, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`PATCH /api/business_units/` + groupID + ` {"name":"n","bu_type":"filter_group","global_filter":false}`,
		`PATCH /api/business_units/` + groupID + ` {"attached_business_units":[]}`,
	}
	if !reflect.DeepEqual(seen, want) {
		t.Errorf("unexpected requests: %v", seen)
	}
}

func TestAPIErrorCarriesTheStatusAndKeepsItsText(t *testing.T) {
	client := businessUnitClient(t, func(req *http.Request) *http.Response {
		return jsonResponse(403, `{"message":"no access"}`)
	})
	_, err := client.GetBusinessUnitGroup("x")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 403 {
		t.Fatalf("expected a typed 403 error, got %v", err)
	}
	if want := "API returned error - status: 403, body: {\"message\":\"no access\"}, error: no access"; !strings.HasPrefix(err.Error(), want) {
		t.Errorf("error text changed: %s", err)
	}
}
