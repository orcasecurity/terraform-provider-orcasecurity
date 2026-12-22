package workflow

import (
	"strings"
	"testing"
)

func linearSteps() []graphStep {
	return []graphStep{
		{ID: "a", Kind: kindWait, Next: "b", NextSet: true},
		{ID: "b", Kind: kindIntegration, Next: "end", NextSet: true},
		{ID: "end", Kind: kindEnd},
	}
}

func branchingSteps() []graphStep {
	return []graphStep{
		{ID: "c", Kind: kindCondition, Targets: []graphTarget{{"condition.case.next", "x"}, {"condition.default", "end"}}},
		{ID: "x", Kind: kindChangeState, Next: "end", NextSet: true},
		{ID: "end", Kind: kindEnd},
	}
}

func problemMessages(problems []graphProblem) string {
	var out []string
	for _, p := range problems {
		out = append(out, p.Message)
	}
	return strings.Join(out, " | ")
}

func TestValidateGraphAcceptsValidGraphs(t *testing.T) {
	if got := validateGraph("a", linearSteps()); len(got) != 0 {
		t.Errorf("linear graph rejected: %s", problemMessages(got))
	}
	if got := validateGraph("c", branchingSteps()); len(got) != 0 {
		t.Errorf("branching graph rejected: %s", problemMessages(got))
	}
}

func TestValidateGraphRejectsInvalidGraphs(t *testing.T) {
	cases := []struct {
		name  string
		start string
		steps func() []graphStep
		want  string
	}{
		{"unknown start", "zzz", linearSteps, "start"},
		{"duplicate id", "a", func() []graphStep {
			s := linearSteps()
			s[1].ID = "a"
			return s
		}, "duplicate"},
		{"unknown next", "a", func() []graphStep {
			s := linearSteps()
			s[0].Next = "nope"
			return s
		}, "nope"},
		{"action without next", "a", func() []graphStep {
			s := linearSteps()
			s[0].NextSet = false
			return s
		}, "requires `next`"},
		{"next on end", "a", func() []graphStep {
			s := linearSteps()
			s[2].NextSet, s[2].Next = true, "a"
			return s
		}, "must not set `next`"},
		{"next on condition", "c", func() []graphStep {
			s := branchingSteps()
			s[0].NextSet, s[0].Next = true, "end"
			return s
		}, "must not set `next`"},
		{"unknown condition target", "c", func() []graphStep {
			s := branchingSteps()
			s[0].Targets[1].ID = "gone"
			return s
		}, "gone"},
		{"no end", "a", func() []graphStep {
			return []graphStep{{ID: "a", Kind: kindWait, Next: "b", NextSet: true}, {ID: "b", Kind: kindWait, Next: "a", NextSet: true}}
		}, "exactly one end"},
		{"two ends", "a", func() []graphStep {
			s := linearSteps()
			s[1].Next = "end2"
			return append(s, graphStep{ID: "end2", Kind: kindEnd})
		}, "exactly one end"},
		{"unreachable", "a", func() []graphStep {
			return append(linearSteps(), graphStep{ID: "orphan", Kind: kindWait, Next: "end", NextSet: true})
		}, "not reachable"},
		{"cycle", "a", func() []graphStep {
			return []graphStep{
				{ID: "a", Kind: kindWait, Next: "b", NextSet: true},
				{ID: "b", Kind: kindCondition, Targets: []graphTarget{{"condition.case.next", "a"}, {"condition.default", "end"}}},
				{ID: "end", Kind: kindEnd},
			}
		}, "cycle"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := problemMessages(validateGraph(tc.start, tc.steps()))
			if !strings.Contains(got, tc.want) {
				t.Errorf("want a problem containing %q, got %q", tc.want, got)
			}
		})
	}
}

func TestValidateGraphSkipsUnknownValues(t *testing.T) {
	steps := linearSteps()
	steps[0].Unknown = true
	steps[0].Next = "nope"
	if got := validateGraph("a", steps); len(got) != 0 {
		t.Errorf("graph with unknown values must not be validated: %s", problemMessages(got))
	}
}
