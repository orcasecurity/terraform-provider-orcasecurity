package business_unit_group

import (
	"context"
	"net/http"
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
