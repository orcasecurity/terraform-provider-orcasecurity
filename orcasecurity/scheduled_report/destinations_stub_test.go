package scheduled_report_test

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"

	"terraform-provider-orcasecurity/orcasecurity"
	"terraform-provider-orcasecurity/orcasecurity/internal/testutils"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	stubReportID = "2b0fc6d4-4b3a-4f44-86b9-6e80881e2a5e"
	s3ConfigID   = "11111111-1111-4111-8111-111111111111"
	s3OtherID    = "11111111-1111-4111-8111-222222222222"
	slackID      = "55555555-5555-4555-8555-555555555555"
	stubAddr     = "orcasecurity_scheduled_report.test"
)

type reportStub struct {
	mu          sync.Mutex
	pins        bool
	listFails   bool
	exists      bool
	report      map[string]any
	linked      map[string]string
	templates   map[string]string
	services    map[string]string
	writes      []map[string]any
	extraReturn []string
}

func newReportStub(t *testing.T, pins bool) *reportStub {
	t.Helper()
	s := &reportStub{
		pins:      pins,
		linked:    map[string]string{},
		templates: map[string]string{s3ConfigID: "tpl-old", s3OtherID: "tpl-other"},
		services:  map[string]string{s3ConfigID: "s3_bucket", s3OtherID: "s3_bucket", slackID: "slack"},
	}
	testutils.StartStubProvider(t, http.HandlerFunc(s.handle))
	return s
}

func (s *reportStub) rename(id, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.templates[id] = name
}

func (s *reportStub) writeBodies() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]map[string]any(nil), s.writes...)
}

func (s *reportStub) pinned(field string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.linked[field]
}

func (s *reportStub) instance() map[string]any {
	out := map[string]any{"id": stubReportID, "status": 1, "share_to_bucket": false, "bucket": nil}
	for k, v := range s.report {
		out[k] = v
	}
	ids := append([]string(nil), s.extraReturn...)
	for field, id := range s.linked {
		out[field] = s.templates[id]
		ids = append(ids, id)
	}
	out["external_service_configs"] = ids
	return out
}

func (s *reportStub) write(body map[string]any) {
	s.writes = append(s.writes, body)
	if s.report == nil {
		s.report = map[string]any{}
	}
	for k, v := range body {
		if k == "external_service_configs" {
			continue
		}
		s.report[k] = v
		if k == "bucket" || (k == "share_to_bucket" && v == false) {
			delete(s.linked, "bucket")
		}
	}
	if ids, ok := body["external_service_configs"].([]any); ok && s.pins {
		for _, id := range ids {
			s.linked["bucket"] = id.(string)
		}
	}
	s.exists = true
}

func (s *reportStub) handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	s.mu.Lock()
	defer s.mu.Unlock()
	reply := func(data any) { _ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": data}) }
	switch {
	case r.URL.Path == "/api/external_service/config" && r.Method == http.MethodGet:
		if s.listFails {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		rows := []map[string]any{}
		for id, svc := range s.services {
			rows = append(rows, map[string]any{"id": id, "service_name": svc, "template_name": s.templates[id]})
		}
		reply(rows)
	case r.URL.Path == "/api/reporting/scheduled_reports" && r.Method == http.MethodPost,
		r.URL.Path == "/api/reporting/scheduled_reports/"+stubReportID && r.Method == http.MethodPatch:
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.write(body)
		w.WriteHeader(http.StatusCreated)
		reply(s.instance())
	case r.URL.Path == "/api/reporting/scheduled_reports/"+stubReportID && r.Method == http.MethodGet && s.exists:
		reply(s.instance())
	case r.URL.Path == "/api/reporting/scheduled_reports/"+stubReportID && r.Method == http.MethodDelete:
		s.exists = false
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusNotFound)
	}
}

func reportConfig(extra string) string {
	return orcasecurity.TestProviderConfig + `
resource "orcasecurity_scheduled_report" "test" {
  name              = "stub-report"
  type              = "alerts_svl"
  format            = "csv"
  recurrence        = "daily"
  first_report_date = "2099-01-01T00:00:00Z"
  export_time       = "00:00:00"
  recipients_emails = ["test@orca.security"]
` + extra + `
}
`
}

var (
	idOnlyConfig  = reportConfig("  share_to_bucket = true\n  bucket_id       = \"" + s3ConfigID + "\"\n")
	idNameConfig  = reportConfig("  share_to_bucket = true\n  bucket_id       = \"" + s3ConfigID + "\"\n  bucket          = \"tpl-old\"\n")
	nameOnlyCfg   = reportConfig("  share_to_bucket = true\n  bucket          = \"tpl-old\"\n")
	emptyPlanStep = func(cfg string, pre func()) resource.TestStep {
		return resource.TestStep{PreConfig: pre, Config: cfg, PlanOnly: true}
	}
)

func renameAfterApply(stub *reportStub) func() {
	return func() { stub.rename(s3ConfigID, "tpl-renamed") }
}

func TestScheduledReportDestinations_IDOnlyStaysStableAcrossRename(t *testing.T) {
	stub := newReportStub(t, true)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: idOnlyConfig, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(stubAddr, "bucket_id", s3ConfigID),
				resource.TestCheckNoResourceAttr(stubAddr, "bucket"),
				func(*terraform.State) error {
					w := stub.writeBodies()
					if len(w) != 1 || w[0]["bucket"] != nil {
						t.Errorf("create sent %v", w)
					}
					return nil
				},
			)},
			emptyPlanStep(idOnlyConfig, nil),
			{PreConfig: renameAfterApply(stub), Config: idOnlyConfig, ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			}},
			{Config: idOnlyConfig, Check: func(*terraform.State) error {
				for _, w := range stub.writeBodies() {
					if v, ok := w["bucket"]; ok {
						t.Errorf("a name was sent for an id-managed destination: %v", v)
					}
				}
				return nil
			}},
		},
	})
}

func TestScheduledReportDestinations_IDWithNameIgnoresServerRename(t *testing.T) {
	stub := newReportStub(t, true)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: idNameConfig},
			emptyPlanStep(idNameConfig, nil),
			emptyPlanStep(idNameConfig, renameAfterApply(stub)),
			{Config: idNameConfig, Check: func(*terraform.State) error {
				for _, w := range stub.writeBodies() {
					if _, ok := w["bucket"]; ok {
						t.Errorf("name sent alongside id: %v", w)
					}
				}
				return nil
			}},
		},
	})
}

func TestScheduledReportDestinations_ImportIsClean(t *testing.T) {
	stub := newReportStub(t, true)
	seed := func() {
		stub.exists = true
		stub.linked["bucket"] = s3ConfigID
		stub.report = map[string]any{
			"name": "stub-report", "type": "alerts_svl", "format": "csv", "recurrence": "daily",
			"share_to_bucket": true, "recipients_emails": []string{"test@orca.security"},
			"first_report_date": "2099-01-01T00:00:00Z", "export_time": "00:00:00",
		}
	}
	for _, tc := range []struct {
		cfg   string
		apply bool
	}{{idOnlyConfig, true}, {idNameConfig, true}} {
		cfg := tc.cfg
		seed()
		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
			Steps: []resource.TestStep{
				{PreConfig: renameAfterApply(stub), Config: cfg, ResourceName: stubAddr, ImportState: true, ImportStatePersist: true, ImportStateId: stubReportID},
				{Config: cfg, PlanOnly: !tc.apply},
				{Config: cfg, PlanOnly: true},
			},
		})
	}
}

func TestScheduledReportDestinations_NameOnlyUnchanged(t *testing.T) {
	stub := newReportStub(t, true)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: nameOnlyCfg, Check: resource.TestCheckNoResourceAttr(stubAddr, "bucket_id")},
			emptyPlanStep(nameOnlyCfg, nil),
			{Config: strings.Replace(nameOnlyCfg, "stub-report", "stub-report-2", 1), Check: func(*terraform.State) error {
				for _, w := range stub.writeBodies() {
					if _, ok := w["external_service_configs"]; ok {
						t.Errorf("name-only write carries external_service_configs: %v", w)
					}
				}
				return nil
			}},
		},
	})
}

func TestScheduledReportDestinations_SwitchIDsAndStop(t *testing.T) {
	stub := newReportStub(t, true)
	otherID := strings.Replace(idOnlyConfig, s3ConfigID, s3OtherID, 1)
	idRemoved := reportConfig("  share_to_bucket = true\n")
	shareOff := reportConfig("  share_to_bucket = false\n")
	pinnedTo := func(want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			if got := stub.pinned("bucket"); got != want {
				t.Errorf("destination pinned to %q, want %q", got, want)
			}
			return nil
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: idOnlyConfig},
			{Config: otherID, Check: resource.TestCheckResourceAttr(stubAddr, "bucket_id", s3OtherID)},
			emptyPlanStep(otherID, nil),
			{Config: idRemoved, PlanOnly: true},
			{Config: idRemoved, Check: pinnedTo(s3OtherID)},
			{Config: shareOff, Check: resource.ComposeAggregateTestCheckFunc(pinnedTo(""), resource.TestCheckNoResourceAttr(stubAddr, "bucket_id"))},
			emptyPlanStep(shareOff, nil),
			{Config: idOnlyConfig, Check: resource.TestCheckResourceAttr(stubAddr, "bucket_id", s3ConfigID)},
			emptyPlanStep(idOnlyConfig, nil),
		},
	})
}

func TestScheduledReportDestinations_NameOnlyReportWithServerLinkedID(t *testing.T) {
	stub := newReportStub(t, true)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: nameOnlyCfg, Check: resource.TestCheckNoResourceAttr(stubAddr, "bucket_id")},
			{PreConfig: func() { stub.mu.Lock(); stub.linked["bucket"] = s3ConfigID; stub.mu.Unlock() }, Config: nameOnlyCfg, PlanOnly: true},
			{Config: strings.Replace(nameOnlyCfg, "stub-report", "stub-report-2", 1), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(stubAddr, "bucket_id", s3ConfigID),
				func(*terraform.State) error {
					w := stub.writeBodies()
					if _, ok := w[len(w)-1]["external_service_configs"]; ok {
						t.Errorf("update sent an id the config does not set: %v", w[len(w)-1])
					}
					return nil
				},
			)},
			emptyPlanStep(strings.Replace(nameOnlyCfg, "stub-report", "stub-report-2", 1), nil),
		},
	})
}

func TestScheduledReportDestinations_UnsupportedServiceIDIgnored(t *testing.T) {
	stub := newReportStub(t, true)
	stub.extraReturn = []string{slackID}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: idOnlyConfig},
			emptyPlanStep(idOnlyConfig, nil),
		},
	})
}

func TestScheduledReportDestinations_LookupFailureFailsRead(t *testing.T) {
	stub := newReportStub(t, true)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: idOnlyConfig},
			{PreConfig: func() { stub.mu.Lock(); stub.listFails = true; stub.mu.Unlock() }, Config: idOnlyConfig, PlanOnly: true,
				ExpectError: regexp.MustCompile(`could not list integrations`)},
			{PreConfig: func() { stub.mu.Lock(); stub.listFails = false; stub.mu.Unlock() }, Config: idOnlyConfig, PlanOnly: true},
		},
	})
}

func TestScheduledReportDestinations_IDsNotLinkedFailsClearly(t *testing.T) {
	newReportStub(t, false)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: idOnlyConfig, ExpectError: regexp.MustCompile(`(?s)was not linked.*bucket_id`)},
		},
	})
}

func TestScheduledReportDestinations_ConfigValidation(t *testing.T) {
	newReportStub(t, true)
	cases := map[string]struct{ extra, err string }{
		"share flag off":  {"  share_to_bucket = false\n  bucket_id       = \"" + s3ConfigID + "\"\n", `bucket_id.*share_to_bucket`},
		"not a uuid":      {"  share_to_bucket = true\n  bucket_id       = \"tpl-old\"\n", `UUID`},
		"snowflake no id": {"  share_to_snowflake = false\n  snowflake_template_id = \"" + s3ConfigID + "\"\n", `snowflake_template_id.*share_to_snowflake`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{Config: reportConfig(tc.extra), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)` + tc.err)},
				},
			})
		})
	}
}

func linkServerSide(stub *reportStub) func() {
	return func() {
		stub.mu.Lock()
		defer stub.mu.Unlock()
		stub.linked["bucket"] = s3ConfigID
	}
}

func TestScheduledReportDestinations_DeletingIDAndNameKeepsTheLink(t *testing.T) {
	stub := newReportStub(t, true)
	bare := reportConfig("  share_to_bucket = true\n")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: idNameConfig},
			{Config: bare, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(stubAddr, "bucket_id", s3ConfigID),
				func(*terraform.State) error {
					w := stub.writeBodies()
					if v, ok := w[len(w)-1]["bucket"]; ok {
						t.Errorf("a name was sent for a linked destination: %v", v)
					}
					if got := stub.pinned("bucket"); got != s3ConfigID {
						t.Errorf("link lost: %q", got)
					}
					return nil
				},
			)},
			emptyPlanStep(bare, nil),
		},
	})
}

func TestScheduledReportDestinations_NameOnlyLinkedReportShowsServerRename(t *testing.T) {
	stub := newReportStub(t, true)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: nameOnlyCfg},
			{PreConfig: func() { linkServerSide(stub)(); stub.rename(s3ConfigID, "tpl-renamed") }, Config: nameOnlyCfg, PlanOnly: true, ExpectNonEmptyPlan: true},
		},
	})
}

func TestScheduledReportDestinations_NameChangeOnLinkedReportRefreshesID(t *testing.T) {
	stub := newReportStub(t, true)
	changed := strings.Replace(nameOnlyCfg, "tpl-old", "tpl-new", 1)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: nameOnlyCfg},
			{PreConfig: linkServerSide(stub), Config: nameOnlyCfg, PlanOnly: true},
			{Config: changed, Check: resource.TestCheckNoResourceAttr(stubAddr, "bucket_id")},
			emptyPlanStep(changed, nil),
		},
	})
}

func TestScheduledReportDestinations_RemovingIDKeepsLinkWithStaleName(t *testing.T) {
	stub := newReportStub(t, true)
	renamedReport := strings.Replace(nameOnlyCfg, "stub-report", "stub-report-2", 1)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: idNameConfig},
			{PreConfig: func() { stub.rename(s3ConfigID, "tpl-renamed") }, Config: renamedReport, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(stubAddr, "bucket_id", s3ConfigID),
				func(*terraform.State) error {
					w := stub.writeBodies()
					if v, ok := w[len(w)-1]["bucket"]; ok {
						t.Errorf("a stale name was sent for a linked destination: %v", v)
					}
					if got := stub.pinned("bucket"); got != s3ConfigID {
						t.Errorf("link lost: %q", got)
					}
					return nil
				},
			)},
			emptyPlanStep(renamedReport, nil),
		},
	})
}
