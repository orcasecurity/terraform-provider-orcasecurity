package automation_v2

import (
	"testing"

	"terraform-provider-orcasecurity/orcasecurity/api_client"
)

func TestAutomationReadsActionType25AsSecurityLake(t *testing.T) {
	setter, ok := extConfigTemplateSetters[api_client.AutomationAwsSecurityLakeID]
	if !ok {
		t.Fatal("no setter for action type 25")
	}
	model := &automationV2ResourceModel{}
	setter(model, &automationV2ExternalConfigTemplateModel{})
	if model.AwsSecurityLakeTemplate == nil {
		t.Error("automation_v2 must keep reading action type 25 into aws_security_lake_template")
	}
}
