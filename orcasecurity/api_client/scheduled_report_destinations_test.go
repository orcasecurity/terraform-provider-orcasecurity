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

	cases := []destinationBodyCase{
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
		{"update with name and id lines deleted never clears the name", &idAndName, ScheduledReport{ShareToBucket: true}, nil, false, false},
		{"update with the id held in state never clears the name", &idOnly, ScheduledReport{ShareToBucket: true}, nil, false, false},
		{"update with the id removed and the same name kept sends no name", &idAndName, nameOf(idAndName), nil, false, false},
		{"update with the id removed and the name changed sends the new name", &idAndName, ScheduledReport{ShareToBucket: true, Bucket: "other"}, nil, true, false},
		{"update name only to nothing clears the name", &nameOnly, ScheduledReport{ShareToBucket: true}, nil, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, tc.assert)
	}
}

type destinationBodyCase struct {
	name      string
	prior     *ScheduledReport
	next      ScheduledReport
	wantIDs   []string
	wantName  bool
	wantClear bool
}

func (tc destinationBodyCase) assert(t *testing.T) {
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
}

func nameOf(r ScheduledReport) ScheduledReport {
	return ScheduledReport{ShareToBucket: true, Bucket: r.Bucket}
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
