package api_client

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const workflowID = "3b1d7a52-0000-4000-8000-000000000001"

const workflowResponse = `{"status":"success","data":{
	"id":"` + workflowID + `","name":"wf","description":"","status":"enabled","organization":"org-1",
	"end_time":null,"priority":3,"version":2,"is_global":true,"business_units":[],
	"trigger":{"sonar_query":{"models":["Alert"],"type":"object_set"}},
	"definition":{"start":"a","steps":[
		{"id":"a","name":null,"next":"c","action":{"type":"wait","seconds":0}},
		{"id":"c","next":null,"action":{"type":"condition","cases":[{"query":{"models":["Alert"],"type":"object_set"},"next":"e","name":null}],"default":"e"}},
		{"id":"e","next":null,"action":{"type":"end"}}]}}}`

func workflowClient(t *testing.T, handler func(req *http.Request) *http.Response) APIClient {
	t.Helper()
	return businessUnitClient(t, handler)
}

func TestGetWorkflowDecodesDefinition(t *testing.T) {
	client := workflowClient(t, func(req *http.Request) *http.Response {
		if req.Method != "GET" || req.URL.Path != "/api/workflows/"+workflowID {
			t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
		}
		return jsonResponse(200, workflowResponse)
	})
	got, err := client.GetWorkflow(workflowID)
	if err != nil || got == nil {
		t.Fatalf("unexpected result: %+v, %v", got, err)
	}
	if got.Version == nil || *got.Version != 2 || got.Priority == nil || *got.Priority != 3 || got.EndTime != nil {
		t.Errorf("unexpected scalars: %+v", got)
	}
	if got.Definition == nil || got.Definition.Start != "a" || len(got.Definition.Steps) != 3 {
		t.Fatalf("unexpected definition: %+v", got.Definition)
	}
	wait := got.Definition.Steps[0]
	if wait.Next == nil || *wait.Next != "c" || wait.Action.Seconds == nil || *wait.Action.Seconds != 0 {
		t.Errorf("unexpected wait step: %+v", wait)
	}
	cond := got.Definition.Steps[1].Action
	if cond.Default != "e" || len(cond.Cases) != 1 || cond.Cases[0].Next != "e" || got.Definition.Steps[1].Next != nil {
		t.Errorf("unexpected condition step: %+v", got.Definition.Steps[1])
	}
}

func TestGetWorkflowNotFound(t *testing.T) {
	client := workflowClient(t, func(req *http.Request) *http.Response {
		return jsonResponse(404, `{"status":"failure"}`)
	})
	got, err := client.GetWorkflow("x")
	if err != nil || got != nil {
		t.Fatalf("expected nil, nil; got %+v, %v", got, err)
	}
}

func TestWorkflowCreateOpSendsApplyOnExistingAsQuery(t *testing.T) {
	for _, apply := range []bool{true, false} {
		client := workflowClient(t, func(req *http.Request) *http.Response {
			assertCreateRequest(t, req, apply)
			return jsonResponse(201, workflowResponse)
		})
		op := client.WorkflowCreateOp(Workflow{Name: "wf", Definition: &WorkflowDefinition{Start: "e", Steps: []WorkflowStep{{ID: "e", Action: WorkflowAction{Type: "end"}}}}}, apply)
		got, err := op.Create()
		if err != nil || got.ID != workflowID {
			t.Fatalf("unexpected result: %+v, %v", got, err)
		}
	}
}

func assertCreateRequest(t *testing.T, req *http.Request, apply bool) {
	t.Helper()
	body, _ := io.ReadAll(req.Body)
	if req.Method != "POST" || req.URL.Path != "/api/workflows" {
		t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
	}
	if (req.URL.Query().Get("apply_on_existing") == "true") != apply {
		t.Errorf("apply_on_existing=%v but query is %q", apply, req.URL.RawQuery)
	}
	if strings.Contains(string(body), "apply_on_existing") {
		t.Errorf("apply_on_existing must not be in the body: %s", body)
	}
	var payload map[string]json.RawMessage
	_ = json.Unmarshal(body, &payload)
	if string(payload["end_time"]) != "null" || string(payload["business_units"]) != "[]" || payload["definition"] == nil {
		t.Errorf("unexpected payload: %s", body)
	}
}

func TestUpdateWorkflowPatchesAndOmitsUnchangedDefinition(t *testing.T) {
	var payloads []map[string]json.RawMessage
	client := workflowClient(t, func(req *http.Request) *http.Response {
		if req.Method != "PATCH" || req.URL.Path != "/api/workflows/"+workflowID {
			t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
		}
		body, _ := io.ReadAll(req.Body)
		var payload map[string]json.RawMessage
		_ = json.Unmarshal(body, &payload)
		payloads = append(payloads, payload)
		return jsonResponse(200, workflowResponse)
	})
	if _, err := client.UpdateWorkflow(workflowID, Workflow{Name: "wf", Status: "disabled"}, false); err != nil {
		t.Fatal(err)
	}
	def := &WorkflowDefinition{Start: "e", Steps: []WorkflowStep{{ID: "e", Action: WorkflowAction{Type: "end"}}}}
	if _, err := client.UpdateWorkflow(workflowID, Workflow{Name: "wf", Definition: def}, true); err != nil {
		t.Fatal(err)
	}
	if _, ok := payloads[0]["definition"]; ok {
		t.Errorf("definition must be omitted when nil: %v", payloads[0])
	}
	if _, ok := payloads[1]["definition"]; !ok {
		t.Errorf("definition must be sent when set: %v", payloads[1])
	}
}

func TestSetWorkflowPriority(t *testing.T) {
	client := workflowClient(t, func(req *http.Request) *http.Response {
		body, _ := io.ReadAll(req.Body)
		if req.Method != "PUT" || req.URL.Path != "/api/workflows/"+workflowID+"/priority" || string(body) != `{"priority":3}` {
			t.Errorf("unexpected request: %s %s %s", req.Method, req.URL.Path, body)
		}
		return jsonResponse(200, workflowResponse)
	})
	got, err := client.SetWorkflowPriority(workflowID, 3)
	if err != nil || got.Priority == nil || *got.Priority != 3 {
		t.Fatalf("unexpected result: %+v, %v", got, err)
	}
}

func TestDeleteWorkflowIgnoresNotFound(t *testing.T) {
	status := 204
	client := workflowClient(t, func(req *http.Request) *http.Response {
		if req.Method != "DELETE" || req.URL.Path != "/api/workflows/"+workflowID {
			t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
		}
		return jsonResponse(status, ``)
	})
	for _, code := range []int{204, 404} {
		status = code
		if err := client.DeleteWorkflow(workflowID); err != nil {
			t.Errorf("status %d: unexpected error %v", code, err)
		}
	}
}

func TestListWorkflowsPagesAndRepeatsActionsFilter(t *testing.T) {
	var queries []map[string][]string
	client := workflowClient(t, func(req *http.Request) *http.Response {
		queries = append(queries, req.URL.Query())
		if req.URL.Query().Get("start_at_index") != "0" {
			return jsonResponse(200, `{"data":[],"total_items":2}`)
		}
		return jsonResponse(200, `{"data":[{"id":"w1","name":"a"},{"id":"w2","name":"b"}],"total_items":2}`)
	})
	got, err := client.ListWorkflows(WorkflowListFilters{Search: "a", BusinessUnit: "bu-1", Actions: []int32{2, 10}})
	if err != nil || len(got) != 2 {
		t.Fatalf("unexpected result: %+v, %v", got, err)
	}
	q := queries[0]
	if !reflect.DeepEqual(q["actions"], []string{"2", "10"}) || q["search"][0] != "a" || q["business_unit"][0] != "bu-1" {
		t.Errorf("unexpected filters: %v", q)
	}
	if len(queries) != 2 || queries[1]["start_at_index"][0] != "2" || !reflect.DeepEqual(queries[1]["actions"], []string{"2", "10"}) {
		t.Errorf("unexpected second page query: %v", queries)
	}
}

func TestListWorkflowIDsByNameMatchesExactTrimmedName(t *testing.T) {
	client := workflowClient(t, func(req *http.Request) *http.Response {
		if req.URL.Query().Get("search") != "wf" {
			t.Errorf("unexpected search: %q", req.URL.RawQuery)
		}
		if req.URL.Query().Get("start_at_index") != "0" {
			return jsonResponse(200, `{"data":[]}`)
		}
		return jsonResponse(200, `{"data":[{"id":"w1","name":" wf "},{"id":"w2","name":"wf2"}]}`)
	})
	got, err := client.ListWorkflowIDsByName(" wf ")
	if err != nil || !reflect.DeepEqual(got, map[string]bool{"w1": true}) {
		t.Fatalf("unexpected result: %v, %v", got, err)
	}
}

func TestWorkflowBodyDescriptionAndEndTime(t *testing.T) {
	empty, when := "", "2031-01-01T00:00:00Z"
	cases := map[string]struct {
		workflow    Workflow
		description string
		endTime     string
	}{
		"unset fields are omitted":  {Workflow{Name: "wf"}, "", ""},
		"empty description is sent": {Workflow{Name: "wf", Description: &empty}, `""`, ""},
		"end time is sent":          {Workflow{Name: "wf", EndTime: &when}, "", `"2031-01-01T00:00:00Z"`},
		"clearing sends null":       {Workflow{Name: "wf", ClearEndTime: true}, "", "null"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			raw, err := json.Marshal(tc.workflow)
			if err != nil {
				t.Fatal(err)
			}
			var payload map[string]json.RawMessage
			_ = json.Unmarshal(raw, &payload)
			if string(payload["description"]) != tc.description || string(payload["end_time"]) != tc.endTime {
				t.Errorf("description=%s end_time=%s in %s", payload["description"], payload["end_time"], raw)
			}
		})
	}
}
