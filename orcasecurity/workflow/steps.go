package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"terraform-provider-orcasecurity/orcasecurity/action_templates"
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
	sortStepsByID(planned.Steps)
	sortStepsByID(current.Steps)
	return !reflect.DeepEqual(planned, current), nil
}

func sortStepsByID(steps []api_client.WorkflowStep) {
	sort.SliceStable(steps, func(i, j int) bool { return steps[i].ID < steps[j].ID })
}

func orderLikePrior(steps []api_client.WorkflowStep, prior []stepModel) []api_client.WorkflowStep {
	rank := make(map[string]int, len(prior))
	for i, p := range prior {
		rank[p.ID.ValueString()] = i
	}
	ordered := append([]api_client.WorkflowStep(nil), steps...)
	sort.SliceStable(ordered, func(i, j int) bool {
		ri, iKnown := rank[ordered[i].ID]
		rj, jKnown := rank[ordered[j].ID]
		if iKnown && jKnown {
			return ri < rj
		}
		return iKnown && !jKnown
	})
	return ordered
}

func stepsFromAPI(ctx context.Context, steps []api_client.WorkflowStep, prior []stepModel) ([]stepModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	priorByID := make(map[string]*stepModel, len(prior))
	for i := range prior {
		priorByID[prior[i].ID.ValueString()] = &prior[i]
	}
	out := make([]stepModel, 0, len(steps))
	for _, s := range orderLikePrior(steps, prior) {
		model, err := stepFromAPI(s, priorByID[s.ID])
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
	if err == nil && prior != nil {
		keepStepEmptyStrings(&model, prior)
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

func keepEmpty(dst *types.String, prior types.String) {
	if dst.IsNull() && tfconv.Known(prior) && prior.ValueString() == "" {
		*dst = prior
	}
}

func keepStepEmptyStrings(dst, prior *stepModel) {
	keepEmpty(&dst.Name, prior.Name)
	keepEmpty(&dst.Next, prior.Next)
	if dst.IntegrationAction != nil && prior.IntegrationAction != nil {
		for _, c := range integrationCodecs {
			c.keepEmpty(dst.IntegrationAction, prior.IntegrationAction)
		}
	}
	if dst.ChangeStateAction != nil && prior.ChangeStateAction != nil {
		keepChangeStateEmptyStrings(dst.ChangeStateAction, prior.ChangeStateAction)
	}
	if dst.Switch != nil && prior.Switch != nil {
		keepSwitchEmptyStrings(dst.Switch, prior.Switch)
	}
	if dst.LlmCondition != nil && prior.LlmCondition != nil {
		keepLlmConditionEmptyStrings(dst.LlmCondition, prior.LlmCondition)
	}
}

func keepSwitchEmptyStrings(dst, prior *switchModel) {
	for i := 0; i < len(dst.Cases) && i < len(prior.Cases); i++ {
		keepEmpty(&dst.Cases[i].Name, prior.Cases[i].Name)
	}
}

func keepLlmConditionEmptyStrings(dst, prior *llmConditionModel) {
	priorByName := make(map[string]types.String, len(prior.Options))
	for _, o := range prior.Options {
		priorByName[o.Name.ValueString()] = o.Description
	}
	for i := range dst.Options {
		if description, ok := priorByName[dst.Options[i].Name.ValueString()]; ok {
			keepEmpty(&dst.Options[i].Description, description)
		}
	}
}

func keepReasonEmptyStrings(dstReason, dstJustification *types.String, priorReason, priorJustification types.String) {
	keepEmpty(dstReason, priorReason)
	keepEmpty(dstJustification, priorJustification)
}

func keepChangeStateEmptyStrings(dst, prior *changeStateActionModel) {
	for _, pair := range [][2]*action_templates.ReasonJustification{{dst.Dismissal, prior.Dismissal}, {dst.ScoreDecrease, prior.ScoreDecrease}, {dst.ScoreIncrease, prior.ScoreIncrease}} {
		if pair[0] != nil && pair[1] != nil {
			keepReasonEmptyStrings(&pair[0].Reason, &pair[0].Justification, pair[1].Reason, pair[1].Justification)
		}
	}
	if dst.Snooze != nil && prior.Snooze != nil {
		keepReasonEmptyStrings(&dst.Snooze.Reason, &dst.Snooze.Justification, prior.Snooze.Reason, prior.Snooze.Justification)
	}
	if dst.ScoreSpecify != nil && prior.ScoreSpecify != nil {
		keepReasonEmptyStrings(&dst.ScoreSpecify.Reason, &dst.ScoreSpecify.Justification, prior.ScoreSpecify.Reason, prior.ScoreSpecify.Justification)
	}
	if dst.ChangeStatus != nil && prior.ChangeStatus != nil {
		keepReasonEmptyStrings(&dst.ChangeStatus.Reason, &dst.ChangeStatus.Justification, prior.ChangeStatus.Reason, prior.ChangeStatus.Justification)
	}
}
