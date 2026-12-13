package automation_v2_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"

	"terraform-provider-orcasecurity/orcasecurity"
	"terraform-provider-orcasecurity/orcasecurity/internal/testutils"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

type automationStub struct {
	mu          sync.Mutex
	exists      bool
	description string
	name        string
	writes      []map[string]any
}

func (s *automationStub) setDescription(v string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.description = v
}

func (s *automationStub) seed(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.exists = true
	s.name = name
}

func (s *automationStub) writeBodies() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]map[string]any(nil), s.writes...)
}

func (s *automationStub) instance() map[string]any {
	return map[string]any{
		"id":           "auto-1",
		"name":         s.name,
		"description":  s.description,
		"status":       "enabled",
		"organization": "org-1",
		"filter":       map[string]any{"sonar_query": map[string]any{"models": []string{"Alert"}, "type": "object_set"}},
		"actions":      []any{map[string]any{"id": "act-1", "type": 4, "data": map[string]any{"reason": "stub"}}},
	}
}

func (s *automationStub) handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	s.mu.Lock()
	defer s.mu.Unlock()
	envelope := func() {
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": s.instance()})
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/api/automations",
		r.Method == http.MethodPut && r.URL.Path == "/api/automations/auto-1":
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.writes = append(s.writes, body)
		s.exists = true
		s.name, _ = body["name"].(string)
		if d, ok := body["description"].(string); ok {
			s.description = d
		}
		envelope()
	case (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.URL.Path == "/api/automations/auto-1" && s.exists:
		envelope()
	case r.Method == http.MethodDelete && r.URL.Path == "/api/automations/auto-1":
		s.exists = false
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "success"})
	default:
		http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusNotFound)
	}
}

func startAutomationStub(t *testing.T) *automationStub {
	t.Helper()
	s := &automationStub{}
	testutils.StartStubProvider(t, http.HandlerFunc(s.handle))
	return s
}

func descriptionStubConfig(description string) string {
	return orcasecurity.TestProviderConfig + `
resource "orcasecurity_automation_v2" "test" {
  name   = "desc-stub"
  status = "enabled"
` + description + `
  filter = {
    sonar_query = jsonencode({
      models = ["Alert"]
      type   = "object_set"
    })
  }
  alert_dismissal_details = {
    reason = "stub"
  }
}
`
}

type descriptionUnchanged struct{}

func (descriptionUnchanged) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	for _, rc := range req.Plan.ResourceChanges {
		if rc.Address != stubAddr || rc.Change == nil {
			continue
		}
		before, _ := rc.Change.Before.(map[string]any)
		after, _ := rc.Change.After.(map[string]any)
		if !reflect.DeepEqual(before["description"], after["description"]) {
			resp.Error = fmt.Errorf("description changed in plan: %v -> %v", before["description"], after["description"])
		}
	}
}

const stubAddr = "orcasecurity_automation_v2.test"

func TestAutomationV2Description_OmittedConverges(t *testing.T) {
	stub := startAutomationStub(t)
	cfg := descriptionStubConfig("")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: func(*terraform.State) error {
					if w := stub.writeBodies(); len(w) != 1 {
						t.Fatalf("expected one create, got %d", len(w))
					} else if _, sent := w[0]["description"]; sent {
						t.Errorf("omitted description must not be sent on create: %v", w[0]["description"])
					}
					return nil
				},
			},
			{Config: cfg, PlanOnly: true},
		},
	})
}

func TestAutomationV2Description_ImportedStateHasNoDiff(t *testing.T) {
	stub := startAutomationStub(t)
	stub.seed("desc-stub")
	cfg := descriptionStubConfig("")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg, ResourceName: stubAddr, ImportState: true, ImportStatePersist: true, ImportStateId: "auto-1"},
			{
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{descriptionUnchanged{}},
				},
			},
		},
	})
}

func TestAutomationV2Description_UIValueKeptWhenOmitted(t *testing.T) {
	stub := startAutomationStub(t)
	cfg := descriptionStubConfig("")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() { stub.setDescription("set in UI") },
				Config:    cfg,
				PlanOnly:  true,
			},
			{
				Config: strings.Replace(cfg, `name   = "desc-stub"`, `name   = "desc-stub-renamed"`, 1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(stubAddr, "description", "set in UI"),
					func(*terraform.State) error {
						w := stub.writeBodies()
						last := w[len(w)-1]
						if last["description"] != "set in UI" {
							t.Errorf("update must carry the UI description, got %v", last["description"])
						}
						return nil
					},
				),
			},
		},
	})
}

func TestAutomationV2Description_ExplicitValuesRoundTrip(t *testing.T) {
	startAutomationStub(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: descriptionStubConfig(`  description = "x"`),
				Check:  resource.TestCheckResourceAttr(stubAddr, "description", "x"),
			},
			{Config: descriptionStubConfig(`  description = "x"`), PlanOnly: true},
			{
				Config: descriptionStubConfig(`  description = ""`),
				Check:  resource.TestCheckResourceAttr(stubAddr, "description", ""),
			},
			{Config: descriptionStubConfig(`  description = ""`), PlanOnly: true},
			{Config: descriptionStubConfig(""), PlanOnly: true},
		},
	})
}
