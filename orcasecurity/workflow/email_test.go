package workflow

import (
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestEmailRecipientsRoundTripKeepsEmptyListAndNull(t *testing.T) {
	cases := map[string]types.List{
		"null":  types.ListNull(types.StringType),
		"empty": types.ListNull(types.StringType),
		"set":   types.ListValueMust(types.StringType, []attr.Value{types.StringValue("a@example.com")}),
	}
	for name, email := range cases {
		t.Run(name, func(t *testing.T) {
			data, ext := encodeEmail(&emailModel{Email: email, MultiAlerts: types.BoolNull(), ExternalConfigID: types.StringValue("cfg")})
			wire, err := json.Marshal(data)
			if err != nil {
				t.Fatal(err)
			}
			var back map[string]interface{}
			if err := json.Unmarshal(wire, &back); err != nil {
				t.Fatal(err)
			}
			got := decodeEmail(back, ext).(*emailModel).Email
			if !got.Equal(email) {
				t.Errorf("email = %s, want %s (wire %s)", got, email, wire)
			}
		})
	}
}

func TestEmailDecodeNormalisesEmptyListsToNull(t *testing.T) {
	got := decodeEmail(map[string]interface{}{"email": []interface{}{}, "asset_tag_keys": []interface{}{"env"}, "custom_tag_keys": []interface{}{}}, nil).(*emailModel)
	if !got.Email.IsNull() || !got.CustomTagKeys.IsNull() || got.AssetTagKeys.IsNull() {
		t.Errorf("got %+v", got)
	}
}

func TestEmailRecipientsAreStableAcrossDefinitionComparison(t *testing.T) {
	payload := map[string]interface{}{"email": []interface{}{"b@example.com", "A@example.com", "b@example.com"}, "multi_alerts": true}
	build := func(m *emailModel) *workflowModel {
		return &workflowModel{Start: str("mail"), Steps: []stepModel{{ID: str("mail"), IntegrationAction: &integrationActionModel{EmailTemplate: m}}}}
	}
	fromAPI := decodeEmail(payload, nil).(*emailModel)
	configured := &emailModel{
		Email:            types.ListValueMust(types.StringType, []attr.Value{str("b@example.com"), str("A@example.com"), str("b@example.com")}),
		AssetTagKeys:     types.ListValueMust(types.StringType, nil),
		CustomTagKeys:    types.ListNull(types.StringType),
		MultiAlerts:      types.BoolValue(true),
		ExternalConfigID: types.StringNull(),
	}
	if changed, err := definitionChanged(build(configured), build(fromAPI)); err != nil || changed {
		t.Errorf("an email list identical to the stored one must not count as a change: changed=%v err=%v", changed, err)
	}
}
