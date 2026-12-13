package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"terraform-provider-orcasecurity/orcasecurity/api_client"
	"terraform-provider-orcasecurity/orcasecurity/integrations_common"
	"terraform-provider-orcasecurity/orcasecurity/tfconv"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	actionTypeCondition = "condition"
	actionTypeSwitch    = "switch"
	actionTypeLlm       = "llm_condition"
	actionTypeAiFixPr   = "ai_fix_pr_action"
	actionTypeWait      = "wait"
	actionTypeEnd       = "end"
	stepsAttr           = "steps"
)

func canonicalJSON(raw json.RawMessage) json.RawMessage {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var v interface{}
	if decoder.Decode(&v) != nil {
		return raw
	}
	out, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return out
}

func decodeQuery(value jsontypes.Normalized, field string) (json.RawMessage, error) {
	raw, diags := integrations_common.DecodeJSONField(value, field)
	if diags.HasError() {
		return nil, fmt.Errorf("%s: %s", diags.Errors()[0].Summary(), diags.Errors()[0].Detail())
	}
	if raw == nil {
		return nil, fmt.Errorf("%s is required", field)
	}
	return canonicalJSON(raw), nil
}

func triggerToAPI(m *triggerModel) (api_client.WorkflowTrigger, error) {
	if m == nil {
		return api_client.WorkflowTrigger{}, fmt.Errorf("trigger is required")
	}
	query, err := decodeQuery(m.SonarQuery, "trigger.sonar_query")
	return api_client.WorkflowTrigger{SonarQuery: query}, err
}

func stepToAPI(s stepModel) (api_client.WorkflowStep, error) {
	step := api_client.WorkflowStep{ID: s.ID.ValueString()}
	if tfconv.StringIsSet(s.Name) {
		step.Name = s.Name.ValueString()
	}
	branching := false
	ok := true
	var err error
	switch {
	case s.IntegrationAction != nil:
		step.Action, ok = integrationToAPI(s.IntegrationAction)
	case s.ChangeStateAction != nil:
		step.Action, ok = changeStateToAPI(s.ChangeStateAction)
	case s.Wait != nil:
		seconds := s.Wait.Seconds.ValueInt64()
		step.Action = api_client.WorkflowAction{Type: actionTypeWait, Seconds: &seconds}
	case s.End != nil:
		step.Action = api_client.WorkflowAction{Type: actionTypeEnd}
		branching = true
	case s.AiFixPrAction != nil:
		step.Action = api_client.WorkflowAction{Type: actionTypeAiFixPr}
	case s.Switch != nil:
		step.Action, err = switchToAPI(step.ID, s.Switch)
		branching = true
	case s.LlmCondition != nil:
		step.Action = llmConditionToAPI(s.LlmCondition)
		branching = true
	case s.Condition != nil && s.Condition.Case != nil:
		query, err := decodeQuery(s.Condition.Case.Query, fmt.Sprintf("steps[%q].condition.case.query", step.ID))
		if err != nil {
			return step, err
		}
		step.Action = api_client.WorkflowAction{
			Type:    actionTypeCondition,
			Cases:   []api_client.WorkflowCase{{Query: query, Next: s.Condition.Case.Next.ValueString()}},
			Default: s.Condition.Default.ValueString(),
		}
		branching = true
	default:
		ok = false
	}
	if err != nil {
		return step, err
	}
	if !ok {
		return step, fmt.Errorf("step %q must set exactly one step type", step.ID)
	}
	if !branching {
		step.Next = stringPtr(s.Next)
	}
	return step, nil
}

func definitionToAPI(m *workflowModel) (*api_client.WorkflowDefinition, error) {
	def := &api_client.WorkflowDefinition{Start: m.Start.ValueString(), Steps: make([]api_client.WorkflowStep, 0, len(m.Steps))}
	for _, s := range m.Steps {
		step, err := stepToAPI(s)
		if err != nil {
			return nil, err
		}
		def.Steps = append(def.Steps, step)
	}
	if tfconv.StringIsSet(m.SiemToken) {
		def.SiemToken = m.SiemToken.ValueString()
	}
	return def, nil
}

// A write that carries a definition creates a new version, even an identical one.
func definitionChanged(plan, state *workflowModel) (bool, error) {
	planned, err := definitionToAPI(plan)
	if err != nil {
		return false, err
	}
	current, err := definitionToAPI(state)
	if err != nil {
		return true, nil
	}
	planned.SiemToken, current.SiemToken = strings.ToLower(planned.SiemToken), strings.ToLower(current.SiemToken)
	return !reflect.DeepEqual(planned, current), nil
}

func stepsFromAPI(ctx context.Context, steps []api_client.WorkflowStep, prior []stepModel) ([]stepModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := make([]stepModel, 0, len(steps))
	for i, s := range steps {
		var priorStep *stepModel
		if i < len(prior) && prior[i].ID.ValueString() == s.ID {
			priorStep = &prior[i]
		}
		model, err := stepFromAPI(s, priorStep)
		if err != nil {
			diags.AddError("Unsupported workflow step", fmt.Sprintf("Step %q: %s", s.ID, err))
			continue
		}
		out = append(out, model)
	}
	return out, diags
}

func stepFromAPI(s api_client.WorkflowStep, prior *stepModel) (stepModel, error) {
	model := stepModel{ID: types.StringValue(s.ID), Name: tfconv.StringOrNull(s.Name), Next: types.StringNull()}
	if s.Next != nil {
		model.Next = tfconv.StringOrNull(*s.Next)
	}
	var err error
	switch s.Action.Type {
	case actionTypeIntegr:
		model.IntegrationAction, err = integrationFromAPI(s.Action)
	case actionTypeChange:
		model.ChangeStateAction, err = changeStateFromAPI(s.Action)
	case actionTypeWait:
		seconds := int64(0)
		if s.Action.Seconds != nil {
			seconds = *s.Action.Seconds
		}
		model.Wait = &waitModel{Seconds: types.Int64Value(seconds)}
	case actionTypeEnd:
		model.End = &endModel{}
	case actionTypeCondition:
		model.Condition, err = conditionFromAPI(s.Action, prior)
	case actionTypeSwitch:
		model.Switch, err = switchFromAPI(s.Action, prior)
	case actionTypeLlm:
		model.LlmCondition = llmConditionFromAPI(s.Action)
	case actionTypeAiFixPr:
		model.AiFixPrAction = &aiFixPrModel{}
	default:
		err = fmt.Errorf("step type %q is not supported by this provider; manage this workflow in the Orca UI", s.Action.Type)
	}
	return model, err
}

func conditionFromAPI(a api_client.WorkflowAction, prior *stepModel) (*conditionModel, error) {
	if len(a.Cases) != 1 {
		return nil, fmt.Errorf("a condition with %d cases is not supported by this provider; manage this workflow in the Orca UI", len(a.Cases))
	}
	planned := jsontypes.NewNormalizedNull()
	if prior != nil && prior.Condition != nil && prior.Condition.Case != nil {
		planned = prior.Condition.Case.Query
	}
	query, diags := integrations_common.EncodeJSONField(a.Cases[0].Query, planned)
	if diags.HasError() {
		return nil, fmt.Errorf("%s", diags.Errors()[0].Summary())
	}
	return &conditionModel{
		Case:    &conditionCaseModel{Query: query, Next: types.StringValue(a.Cases[0].Next)},
		Default: types.StringValue(a.Default),
	}, nil
}

var stringValueType = reflect.TypeOf(types.String{})
var listValueType = reflect.TypeOf(types.List{})

// An empty string or list is stored as omitted by the API, so a configured "" or [] comes back null and would diff forever.
func keepPriorEmptyStrings(dst, prior reflect.Value) {
	switch dst.Kind() {
	case reflect.Pointer:
		if !dst.IsNil() && !prior.IsNil() {
			keepPriorEmptyStrings(dst.Elem(), prior.Elem())
		}
	case reflect.Slice:
		for i := 0; i < dst.Len() && i < prior.Len(); i++ {
			keepPriorEmptyStrings(dst.Index(i), prior.Index(i))
		}
	case reflect.Struct:
		keepPriorEmptyStringsInStruct(dst, prior)
	}
}

func keepPriorEmptyStringsInStruct(dst, prior reflect.Value) {
	if dst.Type() == stringValueType {
		current, old := dst.Interface().(types.String), prior.Interface().(types.String)
		if current.IsNull() && !old.IsNull() && !old.IsUnknown() && old.ValueString() == "" {
			dst.Set(prior)
		}
		return
	}
	if dst.Type() == listValueType {
		current, old := dst.Interface().(types.List), prior.Interface().(types.List)
		if current.IsNull() && !old.IsNull() && !old.IsUnknown() && len(old.Elements()) == 0 {
			dst.Set(prior)
		}
		return
	}
	if !strings.HasPrefix(dst.Type().PkgPath(), "terraform-provider-orcasecurity") {
		return
	}
	for i := 0; i < dst.NumField(); i++ {
		keepPriorEmptyStrings(dst.Field(i), prior.Field(i))
	}
}
