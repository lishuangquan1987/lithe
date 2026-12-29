package main

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
)

// tabUIState is the part of the per-repository session that SourceTree keeps
// while a tab is inactive. Geometry, theme and history display options are
// application settings, not tab state.
type tabUIState struct {
	SidebarPick        string
	SidebarFilter      string
	LogQuery           string
	HistoryRef         string
	HistoryAuthor      string
	HistoryAllBranches bool
	LogLimit           int
	SearchField        string
	SearchText         string
	SearchAllHistory   bool
	SearchLimit        int
	SearchSelected     string
	SelectedCommit     string
	SelectedWCFile     string
	SelectedDetFile    string
	CommitMessage      string
	Amend              bool
	WorkcopyFilter     string
	WorkcopySort       string
	WorkcopyViewMode   string
	WorkcopyQuery      string
	WorkcopyCollapsed  map[string]bool
	PushImmediately    bool
	SidebarCollapsed   map[string]bool
}

type repoTab struct {
	Path       string
	Info       RepoInfo
	UI         tabUIState
	AfterWrite bool
}

func newTabUIState() tabUIState {
	return tabUIState{
		HistoryAllBranches: true, LogLimit: 400,
		SearchField: "message", SearchLimit: 400,
		WorkcopyFilter: workcopyFilterAll, WorkcopySort: workcopySortPath, WorkcopyViewMode: workcopyViewTree,
		WorkcopyCollapsed: map[string]bool{},
		SidebarCollapsed:  map[string]bool{},
	}
}

func cloneBoolMap(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func repoTabKey(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	return filepath.Clean(path)
}

func (a *app) currentTabUIState() tabUIState {
	return tabUIState{
		SidebarPick:        a.sidebarPick.Peek(),
		SidebarFilter:      a.sidebarFilter.Peek(),
		LogQuery:           a.logQuery.Peek(),
		HistoryRef:         a.historyRef.Peek(),
		HistoryAuthor:      a.historyAuthor.Peek(),
		HistoryAllBranches: a.historyAllBranches.Peek(),
		LogLimit:           a.logLimit.Peek(),
		SearchField:        a.search.field.Peek(),
		SearchText:         a.search.text.Peek(),
		SearchAllHistory:   a.search.allHistory.Peek(),
		SearchLimit:        a.search.limit.Peek(),
		SearchSelected:     a.search.selected.Peek(),
		SelectedCommit:     a.selectedCommit.Peek(),
		SelectedWCFile:     a.selectedWCFile.Peek(),
		SelectedDetFile:    a.selectedDetFile.Peek(),
		CommitMessage:      a.commitMessage.Peek(),
		Amend:              a.amend.Peek(),
		WorkcopyFilter:     a.workcopyFilter.Peek(),
		WorkcopySort:       a.workcopySort.Peek(),
		WorkcopyViewMode:   a.workcopyViewMode.Peek(),
		WorkcopyQuery:      a.workcopyQuery.Peek(),
		WorkcopyCollapsed:  cloneBoolMap(a.workcopyCollapsed.Peek()),
		PushImmediately:    a.pushImmediately.Peek(),
		SidebarCollapsed:   cloneBoolMap(a.sidebarCollapsed.Peek()),
	}
}

func (a *app) applyTabUIState(st tabUIState) {
	a.cancelSearchPending()
	a.sidebarPick.Set(st.SidebarPick)
	a.sidebarFilter.Set(st.SidebarFilter)
	a.logQuery.Set(st.LogQuery)
	a.historyRef.Set(st.HistoryRef)
	a.historyAuthor.Set(st.HistoryAuthor)
	a.historyAllBranches.Set(st.HistoryAllBranches)
	if st.LogLimit == 0 {
		st.LogLimit = 400
	}
	a.logLimit.Set(st.LogLimit)
	if st.SearchField == "" {
		st.SearchField = "message"
	}
	if st.SearchLimit < 400 {
		st.SearchLimit = 400
	}
	a.search.field.Set(st.SearchField)
	a.search.text.Set(st.SearchText)
	a.search.allHistory.Set(st.SearchAllHistory)
	a.search.limit.Set(st.SearchLimit)
	a.search.selected.Set(st.SearchSelected)
	a.search.executed.Set(a.search.draft())
	a.search.lastDraft = a.search.draft()
	a.selectedCommit.Set(st.SelectedCommit)
	a.selectedWCFile.Set(st.SelectedWCFile)
	a.selectedDetFile.Set(st.SelectedDetFile)
	a.commitMessage.Set(st.CommitMessage)
	a.amend.Set(st.Amend)
	if st.WorkcopyFilter == "" {
		st.WorkcopyFilter = workcopyFilterAll
	}
	if st.WorkcopySort == "" {
		st.WorkcopySort = workcopySortPath
	}
	if st.WorkcopyViewMode == "" {
		st.WorkcopyViewMode = workcopyViewTree
	}
	a.workcopyFilter.Set(st.WorkcopyFilter)
	a.workcopySort.Set(st.WorkcopySort)
	a.workcopyViewMode.Set(st.WorkcopyViewMode)
	a.workcopyQuery.Set(st.WorkcopyQuery)
	a.workcopyCollapsed.Set(cloneBoolMap(st.WorkcopyCollapsed))
	a.pushImmediately.Set(st.PushImmediately)
	a.sidebarCollapsed.Set(cloneBoolMap(st.SidebarCollapsed))
}

func (a *app) saveActiveTabState() {
	path := repoTabKey(a.repoPath.Peek())
	if path == "" {
		return
	}
	if tab, ok := a.tabs[path]; ok {
		tab.UI = a.currentTabUIState()
	}
}

func (a *app) publishOpenRepos() {
	paths := a.openRepos.Peek()
	kept := make([]string, 0, len(paths))
	for _, path := range paths {
		if _, ok := a.tabs[path]; ok {
			kept = append(kept, path)
		}
	}
	if !slices.Equal(paths, kept) {
		a.openRepos.Set(kept)
	}
}

func (a *app) persistTabs() {
	if a.restoring {
		return
	}
	cfg := a.cfg
	cfg.OpenRepos = cleanOpenRepos(a.openRepos.Peek())
	cfg.LastRepo = a.repoPath.Peek()
	if cfg.LastRepo != "" {
		cfg.LastRepo = repoTabKey(cfg.LastRepo)
	}
	a.saveConfig(cfg)
}

// persistRestoreSession writes a consistent snapshot for an in-progress
// startup restore. It is only used after an explicit user action (closing a
// tab): still-queued and in-flight opens stay in OpenRepos, the closed tab is
// gone, and a cleared restore target is replaced by the current active tab.
func (a *app) persistRestoreSession() {
	if !a.restoring {
		a.persistTabs()
		return
	}
	keep := map[string]bool{}
	for _, path := range a.openRepos.Peek() {
		if key := repoTabKey(path); key != "" {
			keep[key] = true
		}
	}
	for _, path := range a.restoreQueue {
		if key := repoTabKey(path); key != "" {
			keep[key] = true
		}
	}
	inFlight := ""
	if a.openBusy.Peek() {
		inFlight = repoTabKey(a.openTarget.Peek())
		if inFlight != "" {
			keep[inFlight] = true
		}
	}
	candidates := append([]string{}, a.cfg.OpenRepos...)
	candidates = append(candidates, a.openRepos.Peek()...)
	candidates = append(candidates, a.restoreQueue...)
	if inFlight != "" {
		candidates = append(candidates, inFlight)
	}
	ordered := make([]string, 0, len(keep))
	seen := map[string]bool{}
	for _, candidate := range candidates {
		key := repoTabKey(candidate)
		if key == "" || !keep[key] || seen[key] {
			continue
		}
		seen[key] = true
		ordered = append(ordered, key)
	}
	cfg := a.cfg
	cfg.OpenRepos = cleanOpenRepos(ordered)
	if a.restoreTarget == "" {
		cfg.LastRepo = repoTabKey(a.repoPath.Peek())
	}
	a.saveConfig(cfg)
}

func (a *app) replaceTabInfo(rr RepoInfo) {
	key := repoTabKey(rr.Root)
	if tab, ok := a.tabs[key]; ok {
		rr.Root = key
		tab.Info = rr
	}
}

// acceptRepo registers a successfully preflighted repository. An already-open
// path only gets activated; no repository was read twice by openRepo.
func (a *app) acceptRepo(rr RepoInfo) {
	key := repoTabKey(rr.Root)
	if key == "" {
		return
	}
	rr.Root = key
	if _, ok := a.tabs[key]; !ok {
		if len(a.openRepos.Peek()) >= 20 {
			a.notifyWarning("最多同时打开 20 个仓库页签，请先关闭一个")
			return
		}
		a.tabs[key] = &repoTab{Path: key, Info: rr, UI: newTabUIState()}
		paths := append([]string{}, a.openRepos.Peek()...)
		if !slices.Contains(paths, key) {
			paths = append(paths, key)
			a.openRepos.Set(paths)
		}
	} else {
		a.replaceTabInfo(rr)
	}
	a.activateTab(key)
}

// activateTab installs one registered tab, snapshotting the old tab first.
// Starting a new generation makes the workspace show its loading skeleton and
// makes every late read from the previous repository generation stale.
func (a *app) activateTab(path string) {
	key := repoTabKey(path)
	tab, ok := a.tabs[key]
	if !ok {
		return
	}
	if a.repoPath.Peek() == key && a.repoGen.Peek() > 0 {
		return
	}
	a.saveActiveTabState()
	a.stopWatcher()
	if a.cancelRepo != nil {
		a.cancelRepo()
		a.cancelRepo = nil
	}
	ctx, cancel := context.WithCancel(a.backgroundCtx)
	a.repoCtx = ctx
	a.cancelRepo = cancel

	st := tab.UI
	if tab.AfterWrite {
		st.CommitMessage = ""
		st.Amend = false
		tab.AfterWrite = false
		tab.UI = st
	}
	a.applyTabUIState(st)
	a.selectedText.Set("")
	a.repoPath.Set(key)
	a.repoInfo.Set(tab.Info)
	gen := a.repoGen.Peek() + 1
	a.repoGen.Set(gen)
	a.tabToken++

	if a.cfg.Watch.DebounceMs > 0 {
		seq := a.beginWatcherStart()
		go a.startWatcher(ctx, gen, tab.Info, seq)
	}
	a.scheduler.Switch(gen)
	if a.windowHidden {
		a.scheduler.SetVisible(gen, false)
	}
	a.persistTabs()
	if !a.restoring {
		// An explicit tab activation is a repository switch: it becomes the
		// MRU entry and lastRepo. Startup restoration updates these once in
		// finishRestoreTabs instead of persisting partial queues.
		a.rememberRepo(key)
	}
}

// closeRepo removes a tab. Only a tab that owns the running write is protected;
// closing another tab never cancels that write.
func (a *app) closeRepo(path string) bool {
	key := repoTabKey(path)
	if key == "" {
		return false
	}
	if _, ok := a.tabs[key]; !ok {
		return false
	}
	if a.busyCount.Peek() > 0 && a.writeOwnerPath == key {
		a.notifyWarning("此页签的写操作仍在进行，完成后才能关闭")
		return false
	}
	if a.restoring && a.restoreTarget == key {
		// The user closed the saved lastRepo tab while later tabs were still
		// restoring. It must not later be mistaken for a failed restore or be
		// resurrected on the next start.
		a.restoreTarget = ""
		if idx := slices.Index(a.restoreQueue, key); idx >= 0 {
			a.restoreQueue = slices.Delete(a.restoreQueue, idx, idx+1)
		}
	}
	paths := a.openRepos.Peek()
	index := slices.Index(paths, key)
	if index < 0 {
		index = 0
		for i, p := range paths {
			if p == key {
				index = i
				break
			}
		}
	}
	wasActive := a.repoPath.Peek() == key
	if wasActive {
		a.stopWatcher()
		if a.cancelRepo != nil {
			a.cancelRepo()
			a.cancelRepo = nil
		}
	}
	delete(a.tabs, key)
	nextPaths := slices.Delete(append([]string{}, paths...), index, index+1)
	a.openRepos.Set(nextPaths)
	if wasActive {
		if len(nextPaths) > 0 {
			next := index
			if next >= len(nextPaths) {
				next = len(nextPaths) - 1
			}
			a.activateTab(nextPaths[next])
		} else {
			a.tabToken++
			gen := a.repoGen.Peek() + 1
			a.repoPath.Set("")
			a.repoInfo.Set(RepoInfo{})
			a.selectedText.Set("")
			a.repoGen.Set(gen)
			a.scheduler.Switch(gen)
		}
	}
	if a.restoring {
		a.persistRestoreSession()
	} else {
		a.persistTabs()
	}
	return true
}

func (a *app) startRestoreTabs(paths []string, last string) {
	queue := make([]string, 0, len(paths)+1)
	seen := map[string]bool{}
	for _, path := range paths {
		key := repoTabKey(path)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		queue = append(queue, key)
	}
	a.restoreTarget = repoTabKey(last)
	if a.restoreTarget != "" && !seen[a.restoreTarget] {
		queue = append(queue, a.restoreTarget)
	}
	a.restoreQueue = queue
	a.restoring = true
	if len(queue) == 0 {
		a.restoring = false
		a.restoreQueue = nil
		if a.cfg.LastRepo != "" {
			a.startupOpen(a.cfg.LastRepo)
		}
		return
	}
	a.nextRestoreTab()
}

func (a *app) nextRestoreTab() {
	if len(a.restoreQueue) == 0 {
		a.finishRestoreTabs()
		return
	}
	path := a.restoreQueue[0]
	a.restoreQueue = a.restoreQueue[1:]
	a.beginOpen(path, true)
}

func (a *app) afterOpenAttempt(restore bool) {
	if !restore || !a.restoring {
		return
	}
	if len(a.restoreQueue) > 0 {
		a.nextRestoreTab()
		return
	}
	a.finishRestoreTabs()
}

func (a *app) finishRestoreTabs() {
	a.restoring = false
	a.restoreQueue = nil
	target := a.restoreTarget
	a.restoreTarget = ""
	if target != "" {
		if _, ok := a.tabs[target]; ok {
			if a.repoPath.Peek() != target {
				a.activateTab(target)
			} else {
				a.persistTabs()
				a.rememberRepo(target)
			}
			return
		}
	}
	if len(a.tabs) > 0 && a.repoPath.Peek() == "" {
		paths := a.openRepos.Peek()
		if len(paths) > 0 {
			a.activateTab(paths[len(paths)-1])
			return
		}
	}
	// Do not reorder RecentRepos while replaying the saved tab queue. The
	// only repair that already happened is removal of a dead path; a
	// repairable LastRepo failure (missing Git, unsafe repo, old Git) keeps
	// the configured LastRepo and OpenRepos only holds tabs opened this run.
	cfg := a.cfg
	cfg.OpenRepos = cleanOpenRepos(a.openRepos.Peek())
	if target == "" && a.repoPath.Peek() != "" {
		cfg.LastRepo = repoTabKey(a.repoPath.Peek())
	}
	a.saveConfig(cfg)
}

func (a *app) tabName(path string) string {
	if tab, ok := a.tabs[path]; ok && tab.Info.Name != "" {
		return tab.Info.Name
	}
	return filepath.Base(path)
}
