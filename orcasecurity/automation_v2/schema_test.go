package automation_v2

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestOptionalReasonAttrsAreComputedWithKeepEmptyModifier(t *testing.T) {
	r := &automationV2Resource{}
	resp := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, resp)

	for _, blockName := range []string{"alert_dismissal_details", "alert_score_decrease_details", "alert_score_increase_details", "alert_score_specify_details", "snooze_template"} {
		block, ok := resp.Schema.Attributes[blockName].(schema.SingleNestedAttribute)
		if !ok {
			t.Fatalf("%s is not a SingleNestedAttribute", blockName)
		}
		for _, name := range []string{"reason", "justification"} {
			attr, ok := block.Attributes[name].(schema.StringAttribute)
			if !ok {
				t.Fatalf("%s.%s is not a StringAttribute", blockName, name)
			}
			if !attr.Optional || !attr.Computed {
				t.Errorf("%s.%s must be Optional+Computed", blockName, name)
			}
			if len(attr.PlanModifiers) != 1 {
				t.Errorf("%s.%s must have exactly the keep-empty plan modifier, got %d", blockName, name, len(attr.PlanModifiers))
			}
		}
	}
}

func TestKeepEmptyWhenOmitted(t *testing.T) {
	cases := []struct {
		name          string
		config, state types.String
		want          types.String
	}{
		{"omitted, state empty", types.StringNull(), types.StringValue(""), types.StringValue("")},
		{"omitted, state null", types.StringNull(), types.StringNull(), types.StringNull()},
		{"omitted, state set", types.StringNull(), types.StringValue("x"), types.StringNull()},
		{"omitted, create", types.StringNull(), types.StringNull(), types.StringNull()},
		{"configured empty", types.StringValue(""), types.StringNull(), types.StringValue("")},
		{"configured value", types.StringValue("y"), types.StringValue("x"), types.StringValue("y")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := planmodifier.StringRequest{ConfigValue: tc.config, StateValue: tc.state, PlanValue: tc.config}
			resp := &planmodifier.StringResponse{PlanValue: tc.config}
			keepEmptyWhenOmitted{}.PlanModifyString(context.Background(), req, resp)
			if !resp.PlanValue.Equal(tc.want) {
				t.Errorf("plan = %v, want %v", resp.PlanValue, tc.want)
			}
		})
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

func TestSchemaIsDeprecatedInFavourOfWorkflow(t *testing.T) {
	resp := &resource.SchemaResponse{}
	(&automationV2Resource{}).Schema(context.Background(), resource.SchemaRequest{}, resp)
	for _, want := range []string{"orcasecurity_workflow", "2027-03-31", "guides/migrate_automation_to_workflow", "FedRAMP", "orcasecurity_convert_automations"} {
		if !strings.Contains(resp.Schema.DeprecationMessage, want) {
			t.Errorf("deprecation message %q must mention %q", resp.Schema.DeprecationMessage, want)
		}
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

func TestKeepSameInstantEndTime(t *testing.T) {
	cases := []struct {
		name          string
		config, state types.String
		want          types.String
	}{
		{"same instant other offset", types.StringValue("2099-01-01T00:00:00Z"), types.StringValue("2099-01-01T03:00:00+03:00"), types.StringValue("2099-01-01T03:00:00+03:00")},
		{"different instant", types.StringValue("2099-01-02T00:00:00Z"), types.StringValue("2099-01-01T03:00:00+03:00"), types.StringValue("2099-01-02T00:00:00Z")},
		{"omitted clears", types.StringNull(), types.StringValue("2099-01-01T03:00:00+03:00"), types.StringNull()},
		{"create", types.StringValue("2099-01-01T00:00:00Z"), types.StringNull(), types.StringValue("2099-01-01T00:00:00Z")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := planmodifier.StringRequest{ConfigValue: tc.config, StateValue: tc.state, PlanValue: tc.config}
			resp := &planmodifier.StringResponse{PlanValue: tc.config}
			keepSameInstantEndTime{}.PlanModifyString(context.Background(), req, resp)
			if !resp.PlanValue.Equal(tc.want) {
				t.Errorf("plan = %v, want %v", resp.PlanValue, tc.want)
			}
		})
	}
}
