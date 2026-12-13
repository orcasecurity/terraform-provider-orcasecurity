package api_client

import (
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const convertResponse = `{"status":"success","data":{
	"converted":[{"automation_id":"a1","workflow":{"id":"w1","name":"Critical alerts","priority":4,"definition":{"start":"x","steps":[]}}}],
	"failed":[
		{"automation_id":"a2","status_code":409,"error":"Automation is already converted to workflow w9","workflow_id":"w9"},
		{"automation_id":"a3","status_code":400,"error":"Automation has no sonar query"},
		{"automation_id":"a4","status_code":400,"error":{"name":["Too long.","Bad."],"definition":["Broken."]}},
		{"automation_id":"a5","status_code":404,"error":["Automation is not found"]},
		{"automation_id":"a6","status_code":500,"error":null}]}}`

func TestConvertAutomationsToWorkflowsSendsIDsAndDecodesResult(t *testing.T) {
	client := workflowClient(t, func(req *http.Request) *http.Response {
		if req.Method != "POST" || req.URL.Path != "/api/workflows/convert_automations" {
			t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
		}
		raw, _ := io.ReadAll(req.Body)
		if string(raw) != `{"automation_ids":["a1","a2"]}` {
			t.Errorf("unexpected body: %s", raw)
		}
		return jsonResponse(200, convertResponse)
	})
	got, err := client.ConvertAutomationsToWorkflows([]string{"a1", "a2"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantConverted := []ConvertedAutomation{{AutomationID: "a1", Workflow: ConvertedWorkflow{ID: "w1", Name: "Critical alerts"}}}
	if !reflect.DeepEqual(got.Converted, wantConverted) {
		t.Errorf("converted = %+v, want %+v", got.Converted, wantConverted)
	}
	if len(got.Failed) != 5 || got.Failed[0].StatusCode != 409 || got.Failed[0].WorkflowID != "w9" {
		t.Fatalf("unexpected failures: %+v", got.Failed)
	}
	want := []string{
		"Automation is already converted to workflow w9",
		"Automation has no sonar query",
		"definition: Broken.; name: Too long. Bad.",
		"Automation is not found",
		"Unexpected error",
	}
	for i, failure := range got.Failed {
		if reason := failure.Reason(); reason != want[i] {
			t.Errorf("reason %d = %q, want %q", i, reason, want[i])
		}
	}
}

func TestConvertAutomationsToWorkflowsRejectsRequestErrors(t *testing.T) {
	client := workflowClient(t, func(req *http.Request) *http.Response {
		return jsonResponse(400, `{"automation_ids":["Ensure this list has at most 100 items."]}`)
	})
	if _, err := client.ConvertAutomationsToWorkflows([]string{"a1"}); err == nil {
		t.Fatal("expected an error for a 400 response")
	}
}

func TestConvertAutomationsToWorkflowsRequiresDataKey(t *testing.T) {
	client := workflowClient(t, func(req *http.Request) *http.Response {
		return jsonResponse(200, `{"status":"success"}`)
	})
	if _, err := client.ConvertAutomationsToWorkflows([]string{"a1"}); err == nil {
		t.Fatal("expected an error for a response without data")
	}
}

func TestConvertAutomationsToWorkflowsIsNotReplayed(t *testing.T) {
	calls := 0
	client := workflowClient(t, func(req *http.Request) *http.Response {
		calls++
		return jsonResponse(502, `bad gateway`)
	})
	_, err := client.ConvertAutomationsToWorkflows([]string{"a1"})
	if calls != 1 || !errors.Is(err, ErrAmbiguousWrite) || !strings.Contains(err.Error(), "run the action again") {
		t.Errorf("calls = %d, err = %v", calls, err)
	}
}
