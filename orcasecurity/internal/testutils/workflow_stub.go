package testutils

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// WorkflowStub is an in-memory /api/workflows server that mimics the parts of the API the provider
// depends on: unique names, a new version for every write carrying a definition, defaulted step
// fields in responses and priority renumbering.
type WorkflowStub struct {
	mu                    sync.Mutex
	workflows             []map[string]any
	next                  int
	converted             map[string]string
	disabledByMigration   map[string]bool
	SiemTokenInDefinition bool
	Requests              []WorkflowRequest
}

type WorkflowRequest struct {
	Method string
	Path   string
	Query  string
	Body   map[string]any
}

func StartWorkflowStub(t *testing.T) *WorkflowStub {
	t.Helper()
	stub := &WorkflowStub{}
	srv := httptest.NewServer(http.HandlerFunc(stub.handle))
	t.Cleanup(srv.Close)
	t.Setenv("TF_ACC", "1")
	t.Setenv("ORCASECURITY_API_ENDPOINT", srv.URL)
	t.Setenv("ORCASECURITY_API_TOKEN", "stub-token")
	return stub
}

func (s *WorkflowStub) Writes(method string) []WorkflowRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []WorkflowRequest
	for _, r := range s.Requests {
		if r.Method == method {
			out = append(out, r)
		}
	}
	return out
}

// Mutate changes a stored workflow behind the provider's back, like an edit in the UI.
func (s *WorkflowStub) Mutate(name string, change func(w map[string]any)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.workflows {
		if w["name"] == name {
			change(w)
		}
	}
}

func (s *WorkflowStub) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.workflows)
}

func (s *WorkflowStub) Create(name string, steps []any, start string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.insert(map[string]any{"name": name, "definition": map[string]any{"start": start, "steps": steps}, "trigger": map[string]any{"sonar_query": map[string]any{"models": []any{"Alert"}, "type": "object_set"}}})
}

func reply(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if body != nil {
		_ = json.NewEncoder(w).Encode(body)
	}
}

func (s *WorkflowStub) handle(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var body map[string]any
	if r.Body != nil && (r.Method == http.MethodPost || r.Method == http.MethodPatch || r.Method == http.MethodPut) {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	s.Requests = append(s.Requests, WorkflowRequest{r.Method, r.URL.Path, r.URL.RawQuery, body})

	rest, ok := strings.CutPrefix(r.URL.Path, "/api/workflows")
	if !ok {
		reply(w, http.StatusNotFound, nil)
		return
	}
	id, sub, _ := strings.Cut(strings.TrimPrefix(rest, "/"), "/")
	switch {
	case id == "" && r.Method == http.MethodGet:
		s.list(w, r)
	case id == "convert_automations" && r.Method == http.MethodPost:
		s.convertAutomations(w, body)
	case id == "" && r.Method == http.MethodPost:
		s.create(w, body)
	case sub == "priority" && r.Method == http.MethodPut:
		s.setPriority(w, id, body)
	case sub == "":
		s.item(w, r, id, body)
	default:
		reply(w, http.StatusNotFound, nil)
	}
}

func (s *WorkflowStub) find(id string) map[string]any {
	for _, w := range s.workflows {
		if w["id"] == id {
			return w
		}
	}
	return nil
}

func (s *WorkflowStub) list(w http.ResponseWriter, r *http.Request) {
	search := r.URL.Query().Get("search")
	start, _ := strconv.Atoi(r.URL.Query().Get("start_at_index"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	matched := []any{}
	for _, wf := range s.workflows {
		if strings.Contains(strings.ToLower(wf["name"].(string)), strings.ToLower(search)) &&
			matchesActions(wf, r.URL.Query()["actions"]) && matchesBusinessUnit(wf, r.URL.Query().Get("business_unit")) {
			matched = append(matched, wf)
		}
	}
	if start > len(matched) {
		start = len(matched)
	}
	end := len(matched)
	if limit > 0 && start+limit < end {
		end = start + limit
	}
	reply(w, http.StatusOK, map[string]any{"status": "success", "data": matched[start:end], "total_items": len(matched)})
}

func matchesActions(wf map[string]any, actions []string) bool {
	if len(actions) == 0 {
		return true
	}
	def, _ := wf["definition"].(map[string]any)
	steps, _ := def["steps"].([]any)
	for _, raw := range steps {
		action, _ := raw.(map[string]any)["action"].(map[string]any)
		if t, ok := action["action_type"]; ok {
			for _, want := range actions {
				if fmt.Sprint(t) == want {
					return true
				}
			}
		}
	}
	return false
}

func matchesBusinessUnit(wf map[string]any, unit string) bool {
	if unit == "" || wf["is_global"] == true {
		return true
	}
	bus, _ := wf["business_units"].([]any)
	for _, bu := range bus {
		if bu == unit {
			return true
		}
	}
	return false
}

func (s *WorkflowStub) item(w http.ResponseWriter, r *http.Request, id string, body map[string]any) {
	wf := s.find(id)
	if wf == nil {
		reply(w, http.StatusNotFound, map[string]any{"detail": "Not found."})
		return
	}
	switch r.Method {
	case http.MethodGet:
		reply(w, http.StatusOK, map[string]any{"status": "success", "data": wf})
	case http.MethodPatch:
		if name, ok := body["name"].(string); ok && s.nameTaken(name, id) {
			reply(w, http.StatusBadRequest, map[string]any{"name": []string{"Workflow with this name already exists."}})
			return
		}
		if bus, ok := body["business_units"].([]any); ok && fmt.Sprint(bus) != fmt.Sprint(wf["business_units"]) {
			reply(w, http.StatusBadRequest, map[string]any{"errors": map[string]any{"business_units": []string{"You can't change business units"}}})
			return
		}
		s.apply(wf, body)
		reply(w, http.StatusOK, map[string]any{"status": "success", "data": wf})
	case http.MethodDelete:
		s.remove(id)
		reply(w, http.StatusNoContent, nil)
	default:
		reply(w, http.StatusMethodNotAllowed, nil)
	}
}

func (s *WorkflowStub) nameTaken(name, except string) bool {
	for _, wf := range s.workflows {
		if wf["name"] == name && wf["id"] != except {
			return true
		}
	}
	return false
}

func (s *WorkflowStub) create(w http.ResponseWriter, body map[string]any) {
	name, _ := body["name"].(string)
	if s.nameTaken(name, "") {
		reply(w, http.StatusBadRequest, map[string]any{"name": []string{"Workflow with this name already exists."}})
		return
	}
	if body["definition"] == nil {
		reply(w, http.StatusBadRequest, map[string]any{"definition": "A workflow must define its steps"})
		return
	}
	reply(w, http.StatusCreated, map[string]any{"status": "success", "data": s.insert(body)})
}

func (s *WorkflowStub) insert(body map[string]any) map[string]any {
	s.next++
	wf := map[string]any{
		"id": fmt.Sprintf("00000000-0000-4000-8000-%012d", s.next), "organization": "org-1", "description": "",
		"status": "enabled", "end_time": nil, "siem_token": nil, "business_units": []any{}, "is_global": true, "version": 0,
		"priority": len(s.workflows) + 1,
	}
	s.workflows = append(s.workflows, wf)
	s.apply(wf, body)
	return wf
}

func (s *WorkflowStub) apply(wf, body map[string]any) {
	for _, key := range []string{"name", "description", "end_time", "trigger", "business_units"} {
		if v, ok := body[key]; ok {
			wf[key] = v
		}
	}
	if v, ok := body["status"].(string); ok {
		wf["status"] = v
	}
	if bus, ok := wf["business_units"].([]any); ok {
		wf["is_global"] = len(bus) == 0
	}
	if def, ok := body["definition"].(map[string]any); ok {
		wf["version"] = wf["version"].(int) + 1
		wf["definition"] = defaultedDefinition(def)
		wf["siem_token"] = def["siem_token"]
		if s.SiemTokenInDefinition {
			wf["definition"].(map[string]any)["siem_token"] = def["siem_token"]
			wf["siem_token"] = nil
		}
	}
}

func defaultedDefinition(def map[string]any) map[string]any {
	steps, _ := def["steps"].([]any)
	out := make([]any, 0, len(steps))
	for _, raw := range steps {
		step := map[string]any{}
		for k, v := range raw.(map[string]any) {
			step[k] = v
		}
		if _, ok := step["name"]; !ok {
			step["name"] = nil
		}
		if _, ok := step["next"]; !ok {
			step["next"] = nil
		}
		action := map[string]any{}
		for k, v := range step["action"].(map[string]any) {
			action[k] = v
		}
		if t := action["type"]; t == "integration_action" || t == "change_state_action" {
			action["confirm_timeout_seconds"] = nil
		}
		defaultBranchFields(action)
		step["action"] = action
		out = append(out, step)
	}
	return map[string]any{"start": def["start"], "steps": out}
}

func defaultBranchFields(action map[string]any) {
	for key, field := range map[string]string{"cases": "name", "options": "description"} {
		items, _ := action[key].([]any)
		if items == nil {
			continue
		}
		defaulted := make([]any, len(items))
		for i, raw := range items {
			item := map[string]any{}
			for k, v := range raw.(map[string]any) {
				item[k] = v
			}
			if _, ok := item[field]; !ok {
				item[field] = nil
			}
			defaulted[i] = item
		}
		action[key] = defaulted
	}
}

func (s *WorkflowStub) remove(id string) {
	for i, wf := range s.workflows {
		if wf["id"] == id {
			s.workflows = append(s.workflows[:i], s.workflows[i+1:]...)
		}
	}
	for i, wf := range s.workflows {
		wf["priority"] = i + 1
	}
	for automationID, workflowID := range s.converted {
		if workflowID == id {
			delete(s.converted, automationID)
		}
	}
}

func (s *WorkflowStub) setPriority(w http.ResponseWriter, id string, body map[string]any) {
	wf := s.find(id)
	if wf == nil {
		reply(w, http.StatusNotFound, nil)
		return
	}
	target := int(body["priority"].(float64))
	if target > len(s.workflows) {
		target = len(s.workflows)
	}
	var rest []map[string]any
	for _, other := range s.workflows {
		if other["id"] != id {
			rest = append(rest, other)
		}
	}
	ordered := append(append(append([]map[string]any{}, rest[:target-1]...), wf), rest[target-1:]...)
	s.workflows = ordered
	for i, other := range s.workflows {
		other["priority"] = i + 1
	}
	reply(w, http.StatusOK, map[string]any{"status": "success", "data": wf})
}

// SampleSteps is a Slack step followed by the end step; start is "notify".
func SampleSteps() []any {
	return []any{
		map[string]any{"id": "notify", "next": "end", "action": map[string]any{
			"type": "integration_action", "action_type": 2,
			"params": map[string]any{"data": map[string]any{}, "external_config_id": "cfg-slack"},
		}},
		map[string]any{"id": "end", "action": map[string]any{"type": "end"}},
	}
}

// ConvertibleAutomationPrefix marks automation IDs the stub can convert; any other ID is reported as not found,
// and an ID already converted is reported as a conflict.
const ConvertibleAutomationPrefix = "11111111-1111-4111-8111-"

func (s *WorkflowStub) convertAutomations(w http.ResponseWriter, body map[string]any) {
	ids, _ := body["automation_ids"].([]any)
	if len(ids) == 0 || len(ids) > 100 {
		reply(w, http.StatusBadRequest, map[string]any{"automation_ids": []string{"Expected between 1 and 100 items."}})
		return
	}
	if s.converted == nil {
		s.converted = map[string]string{}
		s.disabledByMigration = map[string]bool{}
	}
	converted, failed := []any{}, []any{}
	for _, raw := range ids {
		id, _ := raw.(string)
		switch workflowID, done := s.converted[id]; {
		case done:
			failed = append(failed, map[string]any{"automation_id": id, "status_code": 409, "workflow_id": workflowID,
				"error": "Automation is already converted to workflow " + workflowID})
		case !strings.HasPrefix(id, ConvertibleAutomationPrefix):
			failed = append(failed, map[string]any{"automation_id": id, "status_code": 404, "error": "Automation is not found"})
		default:
			wf := s.insert(map[string]any{"name": "Converted " + id[len(id)-4:], "definition": map[string]any{"start": "end",
				"steps": []any{map[string]any{"id": "end", "action": map[string]any{"type": "end"}}}}})
			s.converted[id] = wf["id"].(string)
			if s.disabledByMigration[id] {
				wf["status"] = "disabled"
			}
			s.disabledByMigration[id] = true
			converted = append(converted, map[string]any{"automation_id": id, "workflow": wf})
		}
	}
	reply(w, http.StatusOK, map[string]any{"status": "success", "data": map[string]any{"converted": converted, "failed": failed}})
}
