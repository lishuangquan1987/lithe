package main

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestHistoryBranchSelectionShowsHistory(t *testing.T) {
	meta := shellTestMeta()
	meta.Refs = append(meta.Refs, Ref{
		Kind: RefLocalBranch, Name: "feature/x", FullName: "refs/heads/feature/x",
	})
	a, _ := newShellFixture(t, meta)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "shell loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.setSidebarPick(meta, sidebarRow{
		Key: "b:refs/heads/feature/x", Kind: sideLocalBranch, Ref: "feature/x", Label: "feature/x",
	})
	waitTesterUntil(t, tt, "branch history title", func() bool { return tt.HasText("历史 · feature/x") })
	if !tt.HasText("历史 · feature/x") {
		t.Fatalf("branch pick left the main pane blank: %q", tt.Texts())
	}
}

func TestLargeWorkcopyListVirtualizesAndSelectionDoesNotRebuildAll(t *testing.T) {
	meta := wcTestMeta()
	meta.Changes = make([]Change, 2000)
	for i := range meta.Changes {
		path := fmt.Sprintf("bulk/file-%04d.go", i)
		meta.Changes[i] = Change{Group: GroupUnstaged, Status: 'M', Path: path, Key: "u\x00" + path}
	}
	f := newWCFixture(t, meta)
	f.tt.Frame()
	initial := f.tt.Stats().Made
	t.Logf("initial Made=%d for %d rows", initial, len(meta.Changes))
	if initial > 500 {
		t.Fatalf("initial list built %d nodes for %d rows; not virtualized", initial, len(meta.Changes))
	}
	before := f.tt.Stats().Made
	f.a.selectedWCFile.Set(meta.Changes[0].Key)
	f.tt.Frame()
	delta := f.tt.Stats().Made - before
	t.Logf("selection Made=%d for %d rows", delta, len(meta.Changes))
	if delta > 200 {
		t.Fatalf("changing selection rebuilt %d nodes for %d rows", delta, len(meta.Changes))
	}
	if u := f.tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads: %v", u)
	}
	if e := f.tt.StaticEffects(); len(e) > 0 {
		t.Fatalf("static effects: %v", e)
	}
}
