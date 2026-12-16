package workflow

import (
	"context"
	"fmt"
	"strings"
	"terraform-provider-orcasecurity/orcasecurity/api_client"
	"terraform-provider-orcasecurity/orcasecurity/integrations_common"
	"terraform-provider-orcasecurity/orcasecurity/tfconv"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	llmNoMatchName = "None of the above"
	maxLlmOptions  = 20
)

func switchSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional:    true,
		Description: "Branches the workflow on ordered cases: runs the `next` step of the first case whose `query` matches the alert, otherwise `default`. The step must not set `next`.",
		Attributes: map[string]schema.Attribute{
			"cases": schema.ListNestedAttribute{
				Required:    true,
				Description: "The cases, evaluated in order. At least one.",
				Validators:  []validator.List{listvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name": schema.StringAttribute{Optional: true, Description: "Display label of the case."},
					"query": schema.StringAttribute{
						CustomType:  jsontypes.NormalizedType{},
						Required:    true,
						Description: "Sonar query as a JSON string, evaluated against the alert.",
					},
					"next": schema.StringAttribute{Required: true, Description: "ID of the step that runs when the query matches."},
				}},
			},
			"default": schema.StringAttribute{Required: true, Description: "ID of the step that runs when no case matches."},
		},
	}
}

func llmConditionSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional: true,
		Description: "Branches the workflow on the answer of an AI model: the model picks one option for the prompt and the alert, and the workflow runs that option's `next` step. `default` runs when it picks none or fails. " +
			"Needs AI features to be enabled for the organization. The step must not set `next`.",
		Attributes: map[string]schema.Attribute{
			"prompt": schema.StringAttribute{
				Required:    true,
				Description: "The question for the model.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"options": schema.ListNestedAttribute{
				Required:    true,
				Description: fmt.Sprintf("The answers the model can pick, between 1 and %d. Names must be unique (ignoring case) and cannot be %q.", maxLlmOptions, llmNoMatchName),
				Validators:  []validator.List{listvalidator.SizeBetween(1, maxLlmOptions), llmOptionNames{}},
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name":        schema.StringAttribute{Required: true, Description: "Option name."},
					"description": schema.StringAttribute{Optional: true, Description: "Tells the model when to pick this option. Empty string is treated as omitted."},
					"next":        schema.StringAttribute{Required: true, Description: "ID of the step that runs when the model picks this option."},
				}},
			},
			"default": schema.StringAttribute{Required: true, Description: "ID of the step that runs when the model picks no option or fails."},
		},
	}
}

func aiFixPrSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional:    true,
		Description: "Asks for an AI-generated fix for the alert and opens a pull request with it. Set to `{}`; it has no settings.",
		Attributes:  map[string]schema.Attribute{},
	}
}

func llmOptionNameProblem(names []string) string {
	seen := map[string]bool{}
	for _, name := range names {
		key := strings.ToLower(strings.TrimSpace(name))
		switch {
		case key == "":
			return "option names must not be empty"
		case key == strings.ToLower(llmNoMatchName):
			return fmt.Sprintf("the option name %q is reserved", llmNoMatchName)
		case seen[key]:
			return fmt.Sprintf("option names must be unique, %q is used twice", strings.TrimSpace(name))
		}
		seen[key] = true
	}
	return ""
}

type llmOptionNames struct{}

func (llmOptionNames) Description(context.Context) string {
	return "option names must be unique and not reserved"
}

func (v llmOptionNames) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (llmOptionNames) ValidateList(_ context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var names []string
	for _, element := range req.ConfigValue.Elements() {
		obj, ok := element.(types.Object)
		if !ok || obj.IsNull() || obj.IsUnknown() {
			return
		}
		name := stringAttr(obj, "name")
		if name.IsUnknown() {
			return
		}
		names = append(names, name.ValueString())
	}
	if problem := llmOptionNameProblem(names); problem != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid AI condition options", problem)
	}
}

func switchToAPI(stepID string, m *switchModel) (api_client.WorkflowAction, error) {
	cases := make([]api_client.WorkflowCase, 0, len(m.Cases))
	for i, c := range m.Cases {
		query, err := decodeQuery(c.Query, fmt.Sprintf("steps[%q].switch.cases[%d].query", stepID, i))
		if err != nil {
			return api_client.WorkflowAction{}, err
		}
		cases = append(cases, api_client.WorkflowCase{Query: query, Next: c.Next.ValueString(), Name: stringPtr(c.Name)})
	}
	return api_client.WorkflowAction{Type: actionTypeSwitch, Cases: cases, Default: m.Default.ValueString()}, nil
}

func switchFromAPI(a api_client.WorkflowAction, prior *stepModel) (*switchModel, error) {
	model := &switchModel{Default: types.StringValue(a.Default), Cases: make([]switchCaseModel, 0, len(a.Cases))}
	for i, c := range a.Cases {
		planned := jsontypes.NewNormalizedNull()
		if prior != nil && prior.Switch != nil && i < len(prior.Switch.Cases) {
			planned = prior.Switch.Cases[i].Query
		}
		query, diags := integrations_common.EncodeJSONField(c.Query, planned)
		if diags.HasError() {
			return nil, fmt.Errorf("%s", diags.Errors()[0].Summary())
		}
		name := types.StringNull()
		if c.Name != nil {
			name = tfconv.StringOrNull(*c.Name)
		}
		model.Cases = append(model.Cases, switchCaseModel{Name: name, Query: query, Next: types.StringValue(c.Next)})
	}
	return model, nil
}

func llmConditionToAPI(m *llmConditionModel) api_client.WorkflowAction {
	options := make([]api_client.WorkflowLLMOption, 0, len(m.Options))
	for _, o := range m.Options {
		options = append(options, api_client.WorkflowLLMOption{Name: o.Name.ValueString(), Description: stringPtr(o.Description), Next: o.Next.ValueString()})
	}
	return api_client.WorkflowAction{Type: actionTypeLlm, Prompt: m.Prompt.ValueString(), Options: options, Default: m.Default.ValueString()}
}

func llmConditionFromAPI(a api_client.WorkflowAction) *llmConditionModel {
	model := &llmConditionModel{Prompt: types.StringValue(a.Prompt), Default: types.StringValue(a.Default), Options: make([]llmOptionModel, 0, len(a.Options))}
	for _, o := range a.Options {
		description := types.StringNull()
		if o.Description != nil {
			description = tfconv.StringOrNull(*o.Description)
		}
		model.Options = append(model.Options, llmOptionModel{Name: types.StringValue(o.Name), Description: description, Next: types.StringValue(o.Next)})
	}
	return model
}

func listTargets(list attr.Value, prefix string, unknown bool) ([]graphTarget, bool) {
	l, ok := list.(types.List)
	if !ok {
		return nil, unknown
	}
	if l.IsUnknown() {
		return nil, true
	}
	var targets []graphTarget
	for i, element := range l.Elements() {
		obj, ok := element.(types.Object)
		if !ok || obj.IsNull() || obj.IsUnknown() {
			return targets, true
		}
		next := stringAttr(obj, "next")
		if next.IsUnknown() {
			unknown = true
		}
		targets = append(targets, graphTarget{fmt.Sprintf("%s[%d].next", prefix, i), next.ValueString()})
	}
	return targets, unknown
}

func branchTargets(kind stepKind, attrObj types.Object, unknown bool) ([]graphTarget, bool) {
	if kind == kindCondition {
		return conditionTargets(attrObj, unknown)
	}
	listName := "cases"
	if kind == kindLlmCondition {
		listName = "options"
	}
	targets, unknown := listTargets(attrObj.Attributes()[listName], string(kind)+"."+listName, unknown)
	def := stringAttr(attrObj, "default")
	if def.IsUnknown() {
		unknown = true
	}
	return append(targets, graphTarget{string(kind) + ".default", def.ValueString()}), unknown
}
