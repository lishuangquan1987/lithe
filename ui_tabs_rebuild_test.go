package main

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestRepoTabSwitchDoesNotBuildAllTenThousandHistoryRows uses two repository
// tabs whose histories each load all 10k rows. Switching tabs may build the
// virtualized rows that become visible, but must not build all 10k rows anew.
func TestRepoTabSwitchDoesNotBuildAllTenThousandHistoryRows(t *testing.T) {
	const count = 10000
	raw := benchCommits(count)
	commitsFor := func(label string) []Commit {
		out := append([]Commit(nil), raw...)
		for i := range out {
			out[i].Subject += " " + label
		}
		return out
	}
	rowsA, lanesA := layoutGraph(commitsFor("alpha"))
	rowsB, lanesB := layoutGraph(commitsFor("beta"))
	a, _, rrA, rrB := tabTestApp(t, nil, nil)
	var loadsA, loadsB atomic.Int32
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, rr RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		rows := rowsA
		lanes := lanesA
		load := loadsA.Add(1)
		label := "alpha"
		if rr.Root == rrB.Root {
			rows = rowsB
			lanes = lanesB
			load = loadsB.Add(1)
			label = "beta"
		}
		if limit > count {
			limit = count
		}
		out := append([]CommitRow(nil), rows[:limit]...)
		if len(out) > 0 {
			out[0].Subject = fmt.Sprintf("commit 9999 %s load%d", label, load)
		}
		return LogModel{RepoGen: gen, Ref: q.Ref, Query: q, Limit: limit, Commits: out,
			MaxLanes: lanes, HasMore: limit < count}, nil
	}
	a.acceptRepo(rrA)
	a.acceptRepo(rrB)
	a.activateTab(rrA.Root)
	tt := ui.NewTester(a.view, 1280, 760)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "tab A loaded", func() bool {
		return a.repoInfo.Peek().Root == rrA.Root && a.sidebarPick.Peek() != ""
	})
	waitForLoad := func(counts *atomic.Int32, label string, before int32) {
		t.Helper()
		waitTesterUntil(t, tt, label+" history load", func() bool {
			n := counts.Load()
			return n > before && tt.HasText(fmt.Sprintf("commit 9999 %s load%d", label, n))
		})
	}
	beforeAOpen := loadsA.Load()
	a.openHistoryWorkspace()
	waitForLoad(&loadsA, "alpha", beforeAOpen)
	beforeAFull := loadsA.Load()
	a.logLimit.Set(count)
	waitForLoad(&loadsA, "alpha", beforeAFull)
	settle := func() {
		for i := 0; i < 6; i++ {
			tt.Frame()
		}
	}
	settle()
	initialMade := tt.Stats().Made

	beforeB := tt.Stats().Made
	if err := tt.Click("beta"); err != nil {
		t.Fatalf("click tab B: %v", err)
	}
	waitTesterUntil(t, tt, "tab B loaded", func() bool {
		return a.repoInfo.Peek().Root == rrB.Root && a.sidebarPick.Peek() != ""
	})
	beforeBOpen := loadsB.Load()
	a.openHistoryWorkspace()
	waitForLoad(&loadsB, "beta", beforeBOpen)
	beforeBFull := loadsB.Load()
	a.logLimit.Set(count)
	waitForLoad(&loadsB, "beta", beforeBFull)
	settle()
	deltaB := tt.Stats().Made - beforeB

	beforeA := tt.Stats().Made
	beforeAReturn := loadsA.Load()
	if err := tt.Click("alpha"); err != nil {
		t.Fatalf("click tab A: %v", err)
	}
	waitTesterUntil(t, tt, "tab A returned", func() bool {
		return a.repoInfo.Peek().Root == rrA.Root
	})
	waitForLoad(&loadsA, "alpha", beforeAReturn)
	settle()
	deltaA := tt.Stats().Made - beforeA
	beforeRefresh := tt.Stats().Made
	beforeARefresh := loadsA.Load()
	a.refreshRev.Set(a.refreshRev.Peek() + 1)
	waitForLoad(&loadsA, "alpha", beforeARefresh)
	settle()
	deltaRefresh := tt.Stats().Made - beforeRefresh
	const budget = 1200
	t.Logf("10k tab switch: initialMade=%d deltaToB=%d deltaBackA=%d deltaRefresh=%d",
		initialMade, deltaB, deltaA, deltaRefresh)
	if initialMade >= budget || deltaB >= budget || deltaA >= budget || deltaRefresh >= budget {
		t.Fatalf("tab history was rebuilt beyond the visible-row budget %d: initial=%d deltaToB=%d deltaBackA=%d deltaRefresh=%d",
			budget, initialMade, deltaB, deltaA, deltaRefresh)
	}
}
