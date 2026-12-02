package agenttest

import (
	"bytes"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"selforg-garden/pkg/society"
)

func TestSummarizeRanksAndHeadToHead(t *testing.T) {
	worlds := [][]teamResult{
		{{Team: "Tested", Score: 10, Count: 2, Alive: 2}, {Team: "A", Score: 8, Count: 2, Alive: 1}, {Team: "B", Score: 12, Count: 2, Alive: 2}},
		{{Team: "Tested", Score: 14, Count: 2, Alive: 2}, {Team: "A", Score: 9, Count: 2, Alive: 2}, {Team: "B", Score: 11, Count: 2, Alive: 2}},
	}
	rows := summarize("", worlds)
	if rows[0].Team != "Tested" || rows[0].Rank != 1 || rows[0].Mean != 12 || rows[0].FirstPlaces != 1 || rows[0].MeanRank != 1.5 {
		t.Fatalf("tested row %+v", rows[0])
	}
	if rows[1].Team != "B" || rows[1].AgentWins != 1 || rows[2].Team != "A" || rows[2].AgentWins != 2 || rows[2].AliveFraction != 0.75 {
		t.Fatalf("opponent rows %+v", rows[1:])
	}
	// SD of {10,14} is 2√2; the t critical value for one degree of freedom is 12.706.
	if want := 12.706 * 2 * math.Sqrt2 / math.Sqrt2; math.Abs(rows[0].CI95-want) > 1e-9 {
		t.Fatalf("CI %v, want %v", rows[0].CI95, want)
	}
	var out bytes.Buffer
	if err := printSummary(&out, Config{AgentName: "Tested", FirstSeed: 1, Seeds: 2, Opponents: []string{"a", "b"}}, defaults().Settings, [][]teamSummary{rows}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Tested finished #1 of 3") {
		t.Fatalf("table:\n%s", out.String())
	}
}

func TestSummaryPath(t *testing.T) {
	if got := summaryPath("x/results.csv"); got != "x/results-summary.csv" {
		t.Fatal(got)
	}
}

func TestAllowTimeoutsCountsSkippedPhases(t *testing.T) {
	slow := func(w *society.World) (func(), error) {
		for _, a := range w.Agents {
			if a.Team == 0 {
				w.Deciders[a.ID] = func(v society.Observation) society.Decision {
					if v.Phase == "eating" {
						return society.Decision{Error: "strategy exceeded the decision time limit; this phase was skipped"}
					}
					return society.Decision{}
				}
			}
		}
		return func() {}, nil
	}
	args := []string{"-output", filepath.Join(t.TempDir(), "r.csv"), "-opponents", "minimalist", "-agent-copies", "1", "-opponent-copies", "1", "-days", "2", "-months", "1", "-plots", "1"}
	if err := Run(slow, args); err == nil || !strings.Contains(err.Error(), "-allow-timeouts") {
		t.Fatalf("strict run: %v", err)
	}
	if err := Run(slow, append(args, "-allow-timeouts")); err != nil {
		t.Fatal(err)
	}
}

func TestVerdictUsesPairedDifference(t *testing.T) {
	// Seeds differ a lot, but the agent beats its rival by exactly 2 in every
	// world: overlapping CIs would call this noise; the paired test does not.
	worlds := [][]teamResult{
		{{Team: "Agent", Score: 102}, {Team: "Rival", Score: 100}},
		{{Team: "Agent", Score: 152}, {Team: "Rival", Score: 150}},
		{{Team: "Agent", Score: 202}, {Team: "Rival", Score: 200}},
	}
	rows := summarize("", worlds)
	if got := rows[1].PairedDiff; got != 2 {
		t.Fatalf("paired difference = %v, want 2", got)
	}
	if v := verdict(rows); !strings.Contains(v, "significant at 95%") {
		t.Fatalf("verdict = %q, want a significant paired result", v)
	}
	noisy := [][]teamResult{
		{{Team: "Agent", Score: 110}, {Team: "Rival", Score: 100}},
		{{Team: "Agent", Score: 95}, {Team: "Rival", Score: 100}},
	}
	if v := verdict(summarize("", noisy)); !strings.Contains(v, "within noise") {
		t.Fatalf("verdict = %q, want within noise", v)
	}
}
