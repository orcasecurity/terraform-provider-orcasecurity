package workflow_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"terraform-provider-orcasecurity/orcasecurity/api_client"
	"terraform-provider-orcasecurity/orcasecurity/internal/testutils"
	"terraform-provider-orcasecurity/orcasecurity/workflow"
)

const (
	okID1 = testutils.ConvertibleAutomationPrefix + "000000000001"
	okID2 = testutils.ConvertibleAutomationPrefix + "000000000002"
	badID = "22222222-2222-4222-8222-000000000009"
)

func TestSummarizeConversionAllConverted(t *testing.T) {
	result := &api_client.ConvertAutomationsResult{Converted: []api_client.ConvertedAutomation{
		{AutomationID: okID1, Workflow: api_client.ConvertedWorkflow{ID: "w1", Name: "First"}},
	}}
	messages, diags := workflow.SummarizeConversion([]string{okID1}, result)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	want := "Converted automation " + okID1 + " to workflow w1 (First)"
	if len(messages) != 1 || messages[0] != want {
		t.Errorf("messages = %q, want [%q]", messages, want)
	}
}

func TestSummarizeConversionReportsEveryFailure(t *testing.T) {
	result := &api_client.ConvertAutomationsResult{
		Converted: []api_client.ConvertedAutomation{{AutomationID: okID1, Workflow: api_client.ConvertedWorkflow{ID: "w1", Name: "First"}}},
		Failed: []api_client.AutomationConversionFailure{
			{AutomationID: okID2, StatusCode: 409, Error: []byte(`"Automation is already converted to workflow w9"`)},
		},
	}
	messages, diags := workflow.SummarizeConversion([]string{okID1, okID2, badID}, result)
	if len(messages) != 3 || !strings.HasPrefix(messages[0], "Converted automation") {
		t.Fatalf("unexpected messages: %q", messages)
	}
	if len(diags.Errors()) != 1 {
		t.Fatalf("want one error diagnostic, got %v", diags)
	}
	err := diags.Errors()[0]
	if err.Summary() != "2 of 3 automations were not converted" {
		t.Errorf("summary = %q", err.Summary())
	}
	for _, want := range []string{
		"1 automation(s) were converted and stay converted",
		okID2 + ": Automation is already converted to workflow w9",
		badID + ": not reported in the response",
	} {
		if !strings.Contains(err.Detail(), want) {
			t.Errorf("detail missing %q:\n%s", want, err.Detail())
		}
	}
}

func TestSummarizeConversionTreatsAlreadyConvertedWithWorkflowAsDone(t *testing.T) {
	result := &api_client.ConvertAutomationsResult{Failed: []api_client.AutomationConversionFailure{
		{AutomationID: okID1, StatusCode: 409, WorkflowID: "w9", Error: []byte(`"Automation is already converted to workflow w9"`)},
	}}
	messages, diags := workflow.SummarizeConversion([]string{okID1}, result)
	if diags.HasError() {
		t.Fatalf("a re-run must be idempotent: %v", diags)
	}
	if len(messages) != 1 || !strings.Contains(messages[0], "already converted to workflow w9") {
		t.Errorf("messages = %q", messages)
	}
}

func convertConfig(ids ...string) string {
	quoted := make([]string, len(ids))
	for i, id := range ids {
		quoted[i] = strconv.Quote(id)
	}
	return fmt.Sprintf(`
terraform {
  required_providers {
    orcasecurity = { source = "orcasecurity/orcasecurity" }
  }
}

provider "orcasecurity" {}

action "orcasecurity_convert_automations" "x" {
  config {
    automation_ids = [%s]
  }
}
`, strings.Join(quoted, ", "))
}

type terraformCLI struct {
	t   *testing.T
	dir string
	env []string
}

func newTerraformCLI(t *testing.T) *terraformCLI {
	t.Helper()
	path, err := exec.LookPath("terraform")
	if err != nil {
		t.Skip("terraform CLI not found")
	}
	out, err := exec.Command(path, "version").Output()
	if err != nil {
		t.Skipf("terraform version failed: %v", err)
	}
	match := regexp.MustCompile(`Terraform v(\d+)\.(\d+)`).FindStringSubmatch(string(out))
	if match == nil {
		t.Skip("cannot parse the terraform version")
	}
	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])
	if major < 1 || (major == 1 && minor < 14) {
		t.Skipf("actions need Terraform 1.14 or later, found %s", match[0])
	}
	work := t.TempDir()
	bin := filepath.Join(work, "bin")
	build := exec.Command("go", "build", "-o", filepath.Join(bin, "terraform-provider-orcasecurity"), ".")
	build.Dir = filepath.Join("..", "..")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the provider: %v\n%s", err, output)
	}
	rc := filepath.Join(work, "dev.tfrc")
	rcBody := fmt.Sprintf("provider_installation {\n  dev_overrides {\n    \"orcasecurity/orcasecurity\" = %q\n  }\n  direct {}\n}\n", bin)
	if err := os.WriteFile(rc, []byte(rcBody), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(work, "config")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return &terraformCLI{t: t, dir: dir, env: append(os.Environ(), "TF_CLI_CONFIG_FILE="+rc, "TF_IN_AUTOMATION=1", "TF_ACC=")}
}

func (c *terraformCLI) run(config string, args ...string) (string, error) {
	c.t.Helper()
	if err := os.WriteFile(filepath.Join(c.dir, "main.tf"), []byte(config), 0o600); err != nil {
		c.t.Fatal(err)
	}
	cmd := exec.Command("terraform", append(args, "-no-color", "-input=false")...)
	cmd.Dir, cmd.Env = c.dir, c.env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

const invoke = "-invoke=action.orcasecurity_convert_automations.x"

func TestConvertAutomationsActionInvokedWithTerraform(t *testing.T) {
	stub := testutils.StartWorkflowStub(t)
	cli := newTerraformCLI(t)

	out, err := cli.run(convertConfig(okID1, okID2), "apply", "-auto-approve", invoke)
	if err != nil {
		t.Fatalf("apply -invoke failed: %v\n%s", err, out)
	}
	for _, id := range []string{okID1, okID2} {
		if !strings.Contains(out, "Converted automation "+id+" to workflow 00000000-0000-4000-8000-") {
			t.Errorf("missing progress message for %s:\n%s", id, out)
		}
	}
	if stub.Count() != 2 {
		t.Errorf("stub holds %d workflows, want 2", stub.Count())
	}

	out, err = cli.run(convertConfig(okID1, badID), "apply", "-auto-approve", invoke)
	if err == nil {
		t.Fatalf("expected a failure when an automation cannot be converted:\n%s", out)
	}
	for _, want := range []string{
		"Automation " + okID1 + " is already converted to workflow",
		"Failed to convert automation " + badID + ": Automation is not found",
		"1 of 2 automations were not converted",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestConvertAutomationsAgainAfterWorkflowIsDeleted(t *testing.T) {
	stub := testutils.StartWorkflowStub(t)
	client, err := api_client.NewAPIClient(new(os.Getenv("ORCASECURITY_API_ENDPOINT")), new("stub-token"))
	if err != nil {
		t.Fatal(err)
	}
	convert := func() *api_client.ConvertAutomationsResult {
		t.Helper()
		result, err := client.ConvertAutomationsToWorkflows([]string{okID1})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	first := convert().Converted[0].Workflow.ID
	if again := convert(); len(again.Converted) != 0 || again.Failed[0].WorkflowID != first {
		t.Fatalf("a re-run must report workflow %s and create nothing: %+v", first, again)
	}
	if err := client.DeleteWorkflow(first); err != nil {
		t.Fatal(err)
	}
	result := convert()
	if len(result.Converted) != 1 || result.Converted[0].Workflow.ID == first {
		t.Fatalf("a re-run after the delete must create a new workflow: %+v", result)
	}
	created, err := client.GetWorkflow(result.Converted[0].Workflow.ID)
	if err != nil {
		t.Fatal(err)
	}
	if created.Status != "disabled" || stub.Count() != 1 {
		t.Errorf("status = %q, workflows = %d, want one disabled workflow", created.Status, stub.Count())
	}
}

func TestConvertAutomationsActionRejectsInvalidConfigAtPlanTime(t *testing.T) {
	testutils.StartWorkflowStub(t)
	cli := newTerraformCLI(t)
	many := make([]string, 101)
	for i := range many {
		many[i] = fmt.Sprintf("11111111-1111-4111-8111-%012d", i)
	}
	cases := map[string]struct {
		config string
		want   string
	}{
		"empty list":    {convertConfig(), "at least 1"},
		"not a uuid":    {convertConfig("not-a-uuid"), "must be a UUID"},
		"duplicate ids": {convertConfig(okID1, okID1), "contains duplicate values"},
		"too many ids":  {convertConfig(many...), "100 elements, got: 101"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			out, err := cli.run(tc.config, "plan")
			if err == nil || !strings.Contains(out, tc.want) {
				t.Errorf("expected a validation error containing %q, got err=%v:\n%s", tc.want, err, out)
			}
		})
	}
}
