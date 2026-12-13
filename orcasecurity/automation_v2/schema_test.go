package automation_v2

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Regression: reason/justification on alert_dismissal_details must be plain
// Optional (non-Computed) string attributes with NO plan modifiers. A plan
// modifier normalizing "" -> null here makes the planned value differ from
// config, which the Plugin Framework rejects with "planned value ... does not
// match config value" for an Optional (non-Computed) attribute. See the
// optionalStringAttr comment.
func TestAlertDismissalReasonHasNoPlanModifier(t *testing.T) {
	r := &automationV2Resource{}
	resp := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, resp)

	block, ok := resp.Schema.Attributes["alert_dismissal_details"].(schema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("alert_dismissal_details is not a SingleNestedAttribute")
	}

	for _, name := range []string{"reason", "justification"} {
		attr, ok := block.Attributes[name].(schema.StringAttribute)
		if !ok {
			t.Fatalf("%s is not a StringAttribute", name)
		}
		if !attr.Optional {
			t.Errorf("%s must be Optional", name)
		}
		if attr.Computed {
			t.Errorf("%s must not be Computed", name)
		}
		if len(attr.PlanModifiers) != 0 {
			t.Errorf("%s must have no plan modifiers, got %d", name, len(attr.PlanModifiers))
		}
	}
}

// priority must be plain Optional (non-Computed) with NO plan modifiers:
// Computed would make every external reorder show as "changed outside
// Terraform" for users who never set it, and a plan modifier on an Optional
// non-Computed attribute is rejected by the framework (see
// optionalStringAttr comment). Exactly one validator (AtLeast(1)) enforces
// the backend's min_value=1.
func TestPrioritySchemaIsOptionalNonComputed(t *testing.T) {
	r := &automationV2Resource{}
	resp := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, resp)

	attr, ok := resp.Schema.Attributes["priority"].(schema.Int64Attribute)
	if !ok {
		t.Fatalf("priority is not an Int64Attribute")
	}
	if !attr.Optional {
		t.Error("priority must be Optional")
	}
	if attr.Computed {
		t.Error("priority must not be Computed")
	}
	if len(attr.PlanModifiers) != 0 {
		t.Errorf("priority must have no plan modifiers, got %d", len(attr.PlanModifiers))
	}
	if len(attr.Validators) != 1 {
		t.Errorf("priority must have exactly 1 validator (AtLeast(1)), got %d", len(attr.Validators))
	}
}

// The server reformats end_time into the organization's UTC offset; equal
// instants must keep the configured form or Terraform reports "inconsistent
// result after apply" for this Optional (non-Computed) attribute.
func TestNormalizeEndTime(t *testing.T) {
	cases := []struct {
		name    string
		current types.String
		server  string
		want    types.String
	}{
		{"empty server clears", types.StringValue("2027-07-19T11:33:19Z"), "", types.StringNull()},
		{"null current takes server", types.StringNull(), "2027-07-19T14:33:19+03:00", types.StringValue("2027-07-19T14:33:19+03:00")},
		{"same instant keeps configured form", types.StringValue("2027-07-19T11:33:19Z"), "2027-07-19T14:33:19+03:00", types.StringValue("2027-07-19T11:33:19Z")},
		{"different instant takes server", types.StringValue("2027-07-19T11:33:19Z"), "2028-01-01T00:00:00+03:00", types.StringValue("2028-01-01T00:00:00+03:00")},
		{"unparseable current takes server", types.StringValue("not-a-time"), "2027-07-19T14:33:19+03:00", types.StringValue("2027-07-19T14:33:19+03:00")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizeEndTime(tc.current, tc.server)
			if !got.Equal(tc.want) {
				t.Errorf("normalizeEndTime(%v, %q) = %v, want %v", tc.current, tc.server, got, tc.want)
			}
		})
	}
}

func TestDescriptionSchemaIsOptionalComputedWithStateForUnknown(t *testing.T) {
	r := &automationV2Resource{}
	resp := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, resp)

	attr, ok := resp.Schema.Attributes["description"].(schema.StringAttribute)
	if !ok {
		t.Fatalf("description is not a StringAttribute")
	}
	if !attr.Optional || !attr.Computed {
		t.Errorf("description must be Optional+Computed, got optional=%v computed=%v", attr.Optional, attr.Computed)
	}
	if len(attr.PlanModifiers) != 1 {
		t.Errorf("description must carry exactly UseStateForUnknown, got %d plan modifiers", len(attr.PlanModifiers))
	}
}

func TestDescriptionRequestAndSettle(t *testing.T) {
	if descriptionForRequest(types.StringNull()) != nil || descriptionForRequest(types.StringUnknown()) != nil {
		t.Error("null/unknown description must not be sent")
	}
	if p := descriptionForRequest(types.StringValue("")); p == nil || *p != "" {
		t.Error("empty description must be sent as an explicit empty string")
	}
	if got := settleDescription(types.StringUnknown(), nil); got.ValueString() != "" || got.IsNull() {
		t.Errorf("unknown + empty server value must settle to known empty, got %v", got)
	}
	server := "from server"
	if got := settleDescription(types.StringUnknown(), &server); got.ValueString() != server {
		t.Errorf("unknown must settle to server value, got %v", got)
	}
	if got := settleDescription(types.StringValue("planned"), &server); got.ValueString() != "planned" {
		t.Errorf("a planned value must be kept, got %v", got)
	}
}
