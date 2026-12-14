package automation_v2

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-orcasecurity/orcasecurity/api_client"
	"terraform-provider-orcasecurity/orcasecurity/internal/testutils"
)

func validateEmailList(t *testing.T, name string, value types.List) bool {
	t.Helper()
	tmpl, ok := testutils.ResourceSchemaAttrs(t, &automationV2Resource{})["email_template"].(schema.SingleNestedAttribute)
	if !ok {
		t.Fatal("email_template is not a SingleNestedAttribute")
	}
	attr, ok := tmpl.Attributes[name].(schema.ListAttribute)
	if !ok {
		t.Fatalf("%s is not a ListAttribute", name)
	}
	resp := &validator.ListResponse{}
	for _, v := range attr.Validators {
		v.ValidateList(context.Background(), validator.ListRequest{ConfigValue: value}, resp)
	}
	return resp.Diagnostics.HasError()
}

func TestEmailTemplate_EmptyListsRejected(t *testing.T) {
	for _, name := range []string{"email", "asset_tag_keys", "custom_tag_keys"} {
		t.Run(name, func(t *testing.T) {
			if !validateEmailList(t, name, types.ListValueMust(types.StringType, nil)) {
				t.Errorf("%s = [] must fail validation", name)
			}
			if validateEmailList(t, name, stringList("a")) {
				t.Errorf("%s with one element must pass validation", name)
			}
			if validateEmailList(t, name, types.ListNull(types.StringType)) {
				t.Errorf("%s null must pass validation", name)
			}
		})
	}
}

func TestEmailTemplate_ImportEmptyListsDecodeToNull(t *testing.T) {
	state := &automationV2ResourceModel{}
	applyV2ActionToState(context.Background(), state, api_client.AutomationV2Action{
		Type: api_client.AutomationEmailID,
		Data: map[string]interface{}{
			"email":           []interface{}{},
			"asset_tag_keys":  []interface{}{},
			"custom_tag_keys": []interface{}{"team"},
		},
	})
	got := state.EmailTemplate
	if got == nil {
		t.Fatal("email_template not populated")
	}
	if !got.EmailAddresses.IsNull() || !got.AssetTagKeys.IsNull() {
		t.Errorf("empty lists must decode to null, got %v / %v", got.EmailAddresses, got.AssetTagKeys)
	}
	if got.CustomTagKeys.IsNull() {
		t.Error("non-empty list must be preserved")
	}
}
