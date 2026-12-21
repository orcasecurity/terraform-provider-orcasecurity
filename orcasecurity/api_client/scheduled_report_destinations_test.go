package api_client

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const (
	testS3ConfigID    = "11111111-1111-4111-8111-111111111111"
	testBlobConfigID  = "22222222-2222-4222-8222-222222222222"
	testGCSConfigID   = "33333333-3333-4333-8333-333333333333"
	testSnowConfigID  = "44444444-4444-4444-8444-444444444444"
	testOtherConfigID = "55555555-5555-4555-8555-555555555555"
)

func bodyOf(t *testing.T, prior *ScheduledReport, next ScheduledReport) map[string]json.RawMessage {
	t.Helper()
	body, err := scheduledReportBody(prior, next)
	if err != nil {
		t.Fatalf("scheduledReportBody: %v", err)
	}
	return body
}

func configIDsIn(t *testing.T, body map[string]json.RawMessage) []string {
	t.Helper()
	raw, ok := body["external_service_configs"]
	if !ok {
		return nil
	}
	ids := []string{}
	if err := json.Unmarshal(raw, &ids); err != nil {
		t.Fatalf("external_service_configs: %v", err)
	}
	return ids
}

func TestScheduledReportBody_Destinations(t *testing.T) {
	idOnly := ScheduledReport{ShareToBucket: true, BucketConfigID: testS3ConfigID}
	idAndName := ScheduledReport{ShareToBucket: true, BucketConfigID: testS3ConfigID, Bucket: "renamed-by-user"}
	nameOnly := ScheduledReport{ShareToBucket: true, Bucket: "tpl"}
	all := ScheduledReport{
		ShareToBucket: true, BucketConfigID: testS3ConfigID,
		ShareToAzureBlob: true, AzureBlobContainerConfigID: testBlobConfigID,
		ShareToGoogleCloudStorage: true, GoogleCloudStorageConfigID: testGCSConfigID,
		ShareToSnowflake: true, SnowflakeConfigID: testSnowConfigID,
	}

	cases := []struct {
		name      string
		prior     *ScheduledReport
		next      ScheduledReport
		wantIDs   []string
		wantName  bool
		wantClear bool
	}{
		{"create with id", nil, idOnly, []string{testS3ConfigID}, false, false},
		{"create with id and name omits the name", nil, idAndName, []string{testS3ConfigID}, false, false},
		{"create name only has no list", nil, nameOnly, nil, true, false},
		{"create with all four ids", nil, all, []string{testS3ConfigID, testBlobConfigID, testGCSConfigID, testSnowConfigID}, false, false},
		{"update adds an id", &nameOnly, idOnly, []string{testS3ConfigID}, false, false},
		{"update keeps id", &idOnly, idOnly, []string{testS3ConfigID}, false, false},
		{"update id plus name over name only never clears the name", &nameOnly, idAndName, []string{testS3ConfigID}, false, false},
		{"update id to id and name never clears", &idAndName, idOnly, []string{testS3ConfigID}, false, false},
		{"update name only to name only has no list", &nameOnly, nameOnly, nil, true, false},
		{"update id removed for a name sends the name", &idOnly, nameOnly, nil, true, false},
		{"update id removed from id and name clears the old name", &idAndName, ScheduledReport{ShareToBucket: true}, nil, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := bodyOf(t, tc.prior, tc.next)
			if got := configIDsIn(t, body); !reflect.DeepEqual(got, tc.wantIDs) {
				t.Errorf("external_service_configs = %v, want %v", got, tc.wantIDs)
			}
			name, hasName := body["bucket"]
			if hasName != (tc.wantName || tc.wantClear) {
				t.Errorf("bucket present = %v (%s), want %v", hasName, name, tc.wantName || tc.wantClear)
			}
			if tc.wantClear && string(name) != `""` {
				t.Errorf("bucket = %s, want an explicit clear", name)
			}
			if tc.wantName && string(name) == `""` {
				t.Errorf("bucket was cleared")
			}
		})
	}
}

func TestScheduledReportBody_AddNameAndAddIDTogether(t *testing.T) {
	body := bodyOf(t, nil, ScheduledReport{ShareToSnowflake: true, SnowflakeConfigID: testSnowConfigID, SnowflakeTemplate: "x"})
	if _, ok := body["snowflake_template"]; ok {
		t.Errorf("snowflake_template must not be sent for an id-managed destination")
	}
}

func TestScheduledReportBody_NameOnlyHasNoConfigsKey(t *testing.T) {
	for _, prior := range []*ScheduledReport{nil, {ShareToBucket: true, Bucket: "a"}} {
		body := bodyOf(t, prior, ScheduledReport{ShareToBucket: true, Bucket: "tpl"})
		if _, ok := body["external_service_configs"]; ok {
			t.Errorf("name-only body carries external_service_configs: %s", body["external_service_configs"])
		}
	}
}

func TestScheduledReportBody_ResponseListIsNotEchoed(t *testing.T) {
	body := bodyOf(t, nil, ScheduledReport{ExternalServiceConfigs: []string{testOtherConfigID}})
	if _, ok := body["external_service_configs"]; ok {
		t.Errorf("response-only list leaked into the request body")
	}
}

func TestScheduledReportUnpinBody(t *testing.T) {
	pinned := ScheduledReport{ShareToBucket: true, BucketConfigID: testS3ConfigID, ShareToSnowflake: true, SnowflakeConfigID: testSnowConfigID}
	cases := []struct {
		name  string
		prior ScheduledReport
		next  ScheduledReport
		want  map[string]interface{}
	}{
		{"nothing removed", pinned, pinned, nil},
		{"id changed", pinned, ScheduledReport{ShareToBucket: true, BucketConfigID: testBlobConfigID, ShareToSnowflake: true, SnowflakeConfigID: testSnowConfigID}, nil},
		{"one id removed", pinned, ScheduledReport{ShareToBucket: true, ShareToSnowflake: true, SnowflakeConfigID: testSnowConfigID}, map[string]interface{}{"share_to_bucket": false}},
		{"both removed", pinned, ScheduledReport{}, map[string]interface{}{"share_to_bucket": false, "share_to_snowflake": false}},
		{"never pinned", ScheduledReport{Bucket: "a"}, ScheduledReport{}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := scheduledReportUnpinBody(tc.prior, tc.next); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("unpin body = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestUpdateScheduledReport_UnpinsBeforeTheMainPatch(t *testing.T) {
	var bodies []map[string]interface{}
	client := newTestAPIClient(&http.Client{Transport: RoundTripFunc(func(req *http.Request) *http.Response {
		raw, _ := io.ReadAll(req.Body)
		body := map[string]interface{}{}
		_ = json.Unmarshal(raw, &body)
		bodies = append(bodies, body)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(testScheduledReportResponse)), Request: req}
	})})
	prior := ScheduledReport{ShareToBucket: true, BucketConfigID: testS3ConfigID}
	next := ScheduledReport{ShareToBucket: true, Bucket: "tpl"}
	if _, err := client.UpdateScheduledReport(testScheduledReportID, prior, next); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 2 {
		t.Fatalf("want 2 PATCHes, got %d", len(bodies))
	}
	if !reflect.DeepEqual(bodies[0], map[string]interface{}{"share_to_bucket": false}) {
		t.Errorf("first PATCH = %v", bodies[0])
	}
	if bodies[1]["bucket"] != "tpl" || bodies[1]["share_to_bucket"] != true {
		t.Errorf("second PATCH = %v", bodies[1])
	}

	bodies = nil
	if _, err := client.UpdateScheduledReport(testScheduledReportID, next, next); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 1 {
		t.Errorf("a name-only update must be one PATCH, got %d", len(bodies))
	}
}

func TestDestinationConfigIDs(t *testing.T) {
	r := ScheduledReport{BucketConfigID: testS3ConfigID, SnowflakeConfigID: testSnowConfigID}
	if got, want := r.DestinationConfigIDs(), []string{testS3ConfigID, testSnowConfigID}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
	if got := (ScheduledReport{}).DestinationConfigIDs(); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

func TestAssignDestinationConfigs(t *testing.T) {
	services := map[string]string{
		testS3ConfigID: S3BucketServiceName, testBlobConfigID: AzureBlobServiceName,
		testGCSConfigID: GoogleCloudStorageServiceName, testSnowConfigID: SnowflakeServiceName,
		testOtherConfigID: "slack",
	}
	r := ScheduledReport{ExternalServiceConfigs: []string{testOtherConfigID, testS3ConfigID, testBlobConfigID, testGCSConfigID, testSnowConfigID, "missing-from-lookup"}}
	r.AssignDestinationConfigs(services)
	want := ScheduledReport{
		BucketConfigID: testS3ConfigID, AzureBlobContainerConfigID: testBlobConfigID,
		GoogleCloudStorageConfigID: testGCSConfigID, SnowflakeConfigID: testSnowConfigID,
		ExternalServiceConfigs: r.ExternalServiceConfigs,
	}
	if !reflect.DeepEqual(r, want) {
		t.Errorf("got %+v", r)
	}

	empty := ScheduledReport{BucketConfigID: "stale"}
	empty.AssignDestinationConfigs(services)
	if empty.BucketConfigID != "" {
		t.Errorf("stale id survived: %q", empty.BucketConfigID)
	}
}

func TestMissingConfigIDs(t *testing.T) {
	if got := MissingConfigIDs([]string{"a", "b"}, []string{"b"}); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("got %v", got)
	}
	if got := MissingConfigIDs([]string{"a"}, []string{"a", "x"}); len(got) != 0 {
		t.Errorf("got %v", got)
	}
	if got := MissingConfigIDs(nil, nil); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

func TestScheduledReportDecodesConfigList(t *testing.T) {
	client := newTestAPIClient(&http.Client{Transport: RoundTripFunc(func(req *http.Request) *http.Response {
		body := `{"data":{"share_to_bucket":true,"external_service_configs":["` + testS3ConfigID + `"]}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Request: req}
	})})
	report, err := client.GetScheduledReport(testScheduledReportID)
	if err != nil || report == nil {
		t.Fatalf("report=%v err=%v", report, err)
	}
	if !reflect.DeepEqual(report.ExternalServiceConfigs, []string{testS3ConfigID}) {
		t.Errorf("got %v", report.ExternalServiceConfigs)
	}
}

func TestListExternalServiceConfigServices(t *testing.T) {
	client := newTestAPIClient(&http.Client{Transport: RoundTripFunc(func(req *http.Request) *http.Response {
		if req.Method != "GET" || req.URL.Path != "/api/external_service/config" || req.URL.RawQuery != "" {
			t.Errorf("unexpected request %s %s", req.Method, req.URL)
		}
		body := `{"status":"success","data":[{"id":"a","service_name":"s3_bucket","template_name":"t"},{"id":"b","service_name":"slack"}]}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Request: req}
	})})
	got, err := client.ListExternalServiceConfigServices()
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"a": "s3_bucket", "b": "slack"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}

	failing := newTestAPIClient(&http.Client{Transport: RoundTripFunc(func(req *http.Request) *http.Response {
		return &http.Response{StatusCode: 500, Body: io.NopCloser(strings.NewReader(`{}`)), Request: req}
	})})
	if _, err := failing.ListExternalServiceConfigServices(); err == nil {
		t.Error("expected an error on a failed lookup")
	}
}
