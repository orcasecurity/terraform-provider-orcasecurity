package workflow

import (
	"fmt"
)

type stepKind string

const (
	kindIntegration  stepKind = "integration_action"
	kindChangeState  stepKind = "change_state_action"
	kindCondition    stepKind = "condition"
	kindSwitch       stepKind = "switch"
	kindLlmCondition stepKind = "llm_condition"
	kindAiFixPr      stepKind = "ai_fix_pr_action"
	kindWait         stepKind = "wait"
	kindEnd          stepKind = "end"
)

type graphTarget struct {
	Field string
	ID    string
}

type graphStep struct {
	ID      string
	Kind    stepKind
	Next    string
	NextSet bool
	Targets []graphTarget
	Unknown bool
}

type graphProblem struct {
	Index   int
	Field   string
	Message string
}

func (s graphStep) branches() bool {
	return s.Kind == kindCondition || s.Kind == kindSwitch || s.Kind == kindLlmCondition
}

func (s graphStep) edges() []string {
	if s.branches() {
		out := make([]string, 0, len(s.Targets))
		for _, t := range s.Targets {
			out = append(out, t.ID)
		}
		return out
	}
	if s.NextSet {
		return []string{s.Next}
	}
	return nil
}

func validateGraph(start string, steps []graphStep) []graphProblem {
	for _, s := range steps {
		if s.Unknown {
			return nil
		}
	}
	var problems []graphProblem
	add := func(index int, field, format string, args ...any) {
		problems = append(problems, graphProblem{index, field, fmt.Sprintf(format, args...)})
	}

	index := map[string]int{}
	ends := 0
	for i, s := range steps {
		if _, dup := index[s.ID]; dup {
			add(i, "id", "duplicate step id %q", s.ID)
			continue
		}
		index[s.ID] = i
		if s.Kind == kindEnd {
			ends++
		}
	}
	if _, ok := index[start]; !ok {
		add(-1, "start", "start references unknown step id %q", start)
	}
	if ends != 1 {
		add(-1, "steps", "a workflow must have exactly one end step, found %d", ends)
	}

	for i, s := range steps {
		problems = append(problems, stepRoutingProblems(i, s, index)...)
	}
	if len(problems) > 0 {
		return problems
	}
	return append(problems, reachabilityProblems(start, steps, index)...)
}

func stepRoutingProblems(i int, s graphStep, index map[string]int) []graphProblem {
	var problems []graphProblem
	switch {
	case s.branches() || s.Kind == kindEnd:
		if s.NextSet {
			problems = append(problems, graphProblem{i, "next", fmt.Sprintf("%s step %q must not set `next`", s.Kind, s.ID)})
		}
	case !s.NextSet:
		problems = append(problems, graphProblem{i, "next", fmt.Sprintf("%s step %q requires `next`", s.Kind, s.ID)})
	case !hasStep(index, s.Next):
		problems = append(problems, graphProblem{i, "next", fmt.Sprintf("step %q points to unknown step id %q", s.ID, s.Next)})
	}
	for _, t := range s.Targets {
		if !hasStep(index, t.ID) {
			problems = append(problems, graphProblem{i, t.Field, fmt.Sprintf("step %q points to unknown step id %q", s.ID, t.ID)})
		}
	}
	return problems
}

func hasStep(index map[string]int, id string) bool {
	_, ok := index[id]
	return ok
}

func reachabilityProblems(start string, steps []graphStep, index map[string]int) []graphProblem {
	const (
		onPath = 1
		done   = 2
	)
	state := map[string]int{}
	var problems []graphProblem
	var visit func(id string)
	visit = func(id string) {
		state[id] = onPath
		for _, next := range steps[index[id]].edges() {
			switch state[next] {
			case onPath:
				problems = append(problems, graphProblem{index[id], "next", fmt.Sprintf("the workflow must not contain a cycle (step %q is part of one)", next)})
			case 0:
				visit(next)
			}
		}
		state[id] = done
	}
	visit(start)
	for i, s := range steps {
		if state[s.ID] == 0 {
			problems = append(problems, graphProblem{i, "id", fmt.Sprintf("step %q is not reachable from start", s.ID)})
		}
	}
	return problems
}
