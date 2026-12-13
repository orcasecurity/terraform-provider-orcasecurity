package api_client

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

const workflowsPath = "/api/workflows"

type Workflow struct {
	ID             string              `json:"id,omitempty"`
	Name           string              `json:"name"`
	Description    *string             `json:"description,omitempty"`
	Status         string              `json:"status,omitempty"`
	BusinessUnits  []string            `json:"business_units"`
	EndTime        *string             `json:"end_time,omitempty"`
	ClearEndTime   bool                `json:"-"`
	Trigger        WorkflowTrigger     `json:"trigger"`
	Definition     *WorkflowDefinition `json:"definition,omitempty"`
	OrganizationID string              `json:"organization,omitempty"`
	Priority       *int64              `json:"priority,omitempty"`
	Version        *int64              `json:"version,omitempty"`
	IsGlobal       bool                `json:"is_global,omitempty"`
	CreatedAt      string              `json:"created_at,omitempty"`
	UpdatedAt      string              `json:"updated_at,omitempty"`
	CreatorName    string              `json:"creator_name,omitempty"`
	CreatorType    string              `json:"creator_type,omitempty"`
	SiemToken      *string             `json:"siem_token,omitempty"`
}

func (w Workflow) DescriptionText() string {
	if w.Description == nil {
		return ""
	}
	return *w.Description
}

func (w Workflow) MarshalJSON() ([]byte, error) {
	type plain Workflow
	out := struct {
		plain
		EndTime json.RawMessage `json:"end_time,omitempty"`
	}{plain: plain(w)}
	switch {
	case w.ClearEndTime:
		out.EndTime = json.RawMessage("null")
	case w.EndTime != nil:
		encoded, err := json.Marshal(*w.EndTime)
		if err != nil {
			return nil, err
		}
		out.EndTime = encoded
	}
	return json.Marshal(out)
}

type WorkflowTrigger struct {
	SonarQuery json.RawMessage `json:"sonar_query,omitempty"`
}

type WorkflowDefinition struct {
	Start     string         `json:"start"`
	Steps     []WorkflowStep `json:"steps"`
	SiemToken string         `json:"siem_token,omitempty"`
}

type WorkflowStep struct {
	ID     string         `json:"id"`
	Name   string         `json:"name,omitempty"`
	Next   *string        `json:"next,omitempty"`
	Action WorkflowAction `json:"action"`
}

type WorkflowAction struct {
	Type       string                 `json:"type"`
	ActionType int32                  `json:"action_type,omitempty"`
	Params     map[string]interface{} `json:"params,omitempty"`
	Seconds    *int64                 `json:"seconds,omitempty"`
	Cases      []WorkflowCase         `json:"cases,omitempty"`
	Default    string                 `json:"default,omitempty"`
	Prompt     string                 `json:"prompt,omitempty"`
	Options    []WorkflowLLMOption    `json:"options,omitempty"`
}

type WorkflowCase struct {
	Query json.RawMessage `json:"query"`
	Next  string          `json:"next"`
	Name  *string         `json:"name,omitempty"`
}

type WorkflowLLMOption struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
	Next        string  `json:"next"`
}

type WorkflowListFilters struct {
	Search       string
	BusinessUnit string
	Actions      []int32
}

func (f WorkflowListFilters) query() url.Values {
	q := url.Values{}
	if f.Search != "" {
		q.Set("search", f.Search)
	}
	if f.BusinessUnit != "" {
		q.Set("business_unit", f.BusinessUnit)
	}
	for _, action := range f.Actions {
		q.Add("actions", strconv.Itoa(int(action)))
	}
	return q
}

func workflowPath(id string) string {
	return workflowsPath + "/" + id
}

// GetWorkflow returns nil, nil when the workflow does not exist.
func (client *APIClient) GetWorkflow(id string) (*Workflow, error) {
	resp, err := client.Get(workflowPath(id))
	if resp != nil && resp.StatusCode() == 404 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return readData[Workflow](resp)
}

// ListWorkflows returns the workflows in server evaluation order (priority ascending).
func (client *APIClient) ListWorkflows(filters WorkflowListFilters) ([]Workflow, error) {
	return paginateOffsetQuery(client, workflowsPath, filters.query(), 300, 500, func(resp *APIResponse) (*[]Workflow, error) {
		var env offsetEnvelope[Workflow]
		err := resp.ReadJSON(&env)
		return env.Data, err
	})
}

// search is a substring match on the name.
func (client *APIClient) ListWorkflowIDsByName(name string) (map[string]bool, error) {
	all, err := client.ListWorkflows(WorkflowListFilters{Search: strings.TrimSpace(name)})
	if err != nil {
		return nil, err
	}
	return idsWhere(all, func(w *Workflow) string { return w.ID }, func(w *Workflow) bool { return sameName(w.Name, name) }), nil
}

func (client *APIClient) WorkflowCreateOp(workflow Workflow, applyOnExisting bool) CreateOp[Workflow] {
	return CreateOp[Workflow]{
		What:   fmt.Sprintf("workflow named %q", workflow.Name),
		ID:     func(o *Workflow) string { return o.ID },
		Create: func() (*Workflow, error) { return client.createWorkflow(workflow, applyOnExisting) },
		IDs:    func() (map[string]bool, error) { return client.ListWorkflowIDsByName(workflow.Name) },
		Get:    client.GetWorkflow,
	}
}

func workflowBody(workflow Workflow) Workflow {
	if workflow.BusinessUnits == nil {
		workflow.BusinessUnits = []string{}
	}
	return workflow
}

func workflowCreateBody(workflow Workflow) Workflow {
	if workflow.Description == nil {
		empty := ""
		workflow.Description = &empty
	}
	workflow.ClearEndTime = workflow.ClearEndTime || workflow.EndTime == nil
	return workflowBody(workflow)
}

func workflowWritePath(path string, applyOnExisting bool) string {
	if applyOnExisting {
		return path + "?apply_on_existing=true"
	}
	return path
}

func (client *APIClient) createWorkflow(workflow Workflow, applyOnExisting bool) (*Workflow, error) {
	resp, err := client.PostCreate(workflowWritePath(workflowsPath, applyOnExisting), workflowCreateBody(workflow))
	if err != nil {
		return nil, err
	}
	return readData[Workflow](resp)
}

// Every write that carries a definition creates a new version, so a nil Definition is left out of the PATCH.
func (client *APIClient) UpdateWorkflow(id string, workflow Workflow, applyOnExisting bool) (*Workflow, error) {
	resp, err := client.Patch(workflowWritePath(workflowPath(id), applyOnExisting), workflowBody(workflow))
	if err != nil {
		return nil, err
	}
	return readData[Workflow](resp)
}

// The server clamps the position to the organization's highest priority, so callers compare the returned Priority.
func (client *APIClient) SetWorkflowPriority(id string, priority int64) (*Workflow, error) {
	payload := struct {
		Priority int64 `json:"priority"`
	}{Priority: priority}
	resp, err := client.Put(workflowPath(id)+"/priority", payload)
	if err != nil {
		return nil, err
	}
	return readData[Workflow](resp)
}

type ConvertedWorkflow struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ConvertedAutomation struct {
	AutomationID string            `json:"automation_id"`
	Workflow     ConvertedWorkflow `json:"workflow"`
}

type AutomationConversionFailure struct {
	AutomationID string          `json:"automation_id"`
	StatusCode   int             `json:"status_code"`
	WorkflowID   string          `json:"workflow_id,omitempty"`
	Error        json.RawMessage `json:"error"`
}

type ConvertAutomationsResult struct {
	Converted []ConvertedAutomation         `json:"converted"`
	Failed    []AutomationConversionFailure `json:"failed"`
}

// Reason flattens the failure text, which is a plain message or a validation error shaped as a list or a map of lists.
func (f AutomationConversionFailure) Reason() string {
	var decoded any
	if err := json.Unmarshal(f.Error, &decoded); err != nil {
		return "Unexpected error"
	}
	if text := strings.TrimSpace(errorText(decoded)); text != "" {
		return text
	}
	return "Unexpected error"
}

func errorText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		parts := make([]string, 0, len(t))
		for _, item := range t {
			parts = append(parts, errorText(item))
		}
		return strings.Join(parts, " ")
	case map[string]any:
		keys := make([]string, 0, len(t))
		for key := range t {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			parts = append(parts, key+": "+errorText(t[key]))
		}
		return strings.Join(parts, "; ")
	}
	return ""
}

// Not retried: a replay would convert twice. Items are converted independently: a failed item does not undo the converted ones, and the request itself succeeds.
func (client *APIClient) ConvertAutomationsToWorkflows(ids []string) (*ConvertAutomationsResult, error) {
	payload := struct {
		AutomationIDs []string `json:"automation_ids"`
	}{AutomationIDs: ids}
	resp, err := client.PostCreate(workflowsPath+"/convert_automations", payload)
	if errors.Is(err, ErrAmbiguousWrite) {
		return nil, fmt.Errorf("the conversion may have partly completed, run the action again: automations that were converted are reported as already converted with their workflow: %w", err)
	}
	if err != nil {
		return nil, err
	}
	return readData[ConvertAutomationsResult](resp)
}

func (client *APIClient) DeleteWorkflow(id string) error {
	resp, err := client.Delete(workflowPath(id))
	if resp != nil && resp.StatusCode() == 404 {
		return nil
	}
	return err
}
