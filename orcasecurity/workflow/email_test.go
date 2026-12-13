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
		"empty": types.ListValueMust(types.StringType, nil),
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
