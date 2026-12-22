package workflow_test

import (
	"testing"

	"terraform-provider-orcasecurity/orcasecurity"
	"terraform-provider-orcasecurity/orcasecurity/internal/testutils"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

func TestWorkflowImportedWithEmptyStringsPlansNoUpdate(t *testing.T) {
	stub := testutils.StartWorkflowStub(t)
	config := workflowConfig{extra: `description = ""
  end_time    = ""`}.hcl()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_7_0)},
		Steps: []resource.TestStep{
			{Config: config},
			{Config: orcasecurity.TestProviderConfig + `
removed {
  from = orcasecurity_workflow.t
  lifecycle {
    destroy = false
  }
}
`},
			{Config: config, ResourceName: address, ImportState: true, ImportStateId: "00000000-0000-4000-8000-000000000001", ImportStatePersist: true},
			{Config: config, Check: checkNoWrites(stub)},
		},
	})
}
