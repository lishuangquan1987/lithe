package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

// dialogSpec is what an error dialog shows. It is the shared shape of the
// dialog code and the app's error reporting; every field is plain text.
type dialogSpec struct {
	Title   string
	Summary string
	Next    string
	Raw     string
}

// appHooks are the side effects tests replace. Production points every field
// at the real function wrapped here.
type appHooks struct {
	openRepo             func(context.Context, *gitRunner, string) (RepoInfo, error)
	loadMeta             func(context.Context, *gitRunner, RepoInfo) (Meta, error)
	loadHistory          func(context.Context, *gitRunner, RepoInfo, HistoryQuery, int, int) (LogModel, error)
	loadDiffPatch        func(context.Context, *gitRunner, RepoInfo, DiffRequest) (DiffPatch, error)
	loadAuthorIdentity   func(context.Context, *gitRunner, RepoInfo) (AuthorIdentity, error)
	loadCommitTemplate   func(context.Context, *gitRunner, RepoInfo) (string, error)
	headMessage          func(context.Context, *gitService, RepoInfo) (string, error)
	loadCommitDetail     func(context.Context, *gitRunner, RepoInfo, Commit) (CommitDetail, error)
	loadStashDetail      func(context.Context, *gitRunner, RepoInfo, Stash) (StashDetail, error)
	verifyCommit         func(context.Context, *gitRunner, RepoInfo, string) error
	searchAll            func(context.Context, *gitRunner, RepoInfo, SearchQuery, int, int) (SearchResult, error)
	searchPaths          func(context.Context, *gitRunner, RepoInfo, []string, int) (map[string][]string, error)
	loadFileDiff         func(context.Context, *gitRunner, RepoInfo, DiffRequest, int, int, *diffCache) (FileDiff, error)
	continueOp           func(context.Context, *gitService, RepoInfo, string) error
	abortOp              func(context.Context, *gitService, RepoInfo, string) error
	skipOp               func(context.Context, *gitService, RepoInfo, string) error
	createTag            func(context.Context, *gitService, RepoInfo, TagOptions) error
	resetCommit          func(context.Context, *gitService, RepoInfo, string, string) error
	fetchWithOptions     func(context.Context, *gitService, RepoInfo, FetchOptions) error
	pullWithOptions      func(context.Context, *gitService, RepoInfo, PullRequest) error
	pushWithOptions      func(context.Context, *gitService, RepoInfo, PushRequest) error
	remoteURLs           func(context.Context, *gitRunner, RepoInfo) (map[string]string, error)
	addRemote            func(context.Context, *gitService, RepoInfo, string, string) error
	removeRemote         func(context.Context, *gitService, RepoInfo, string) error
	loadGitFlowConfig    func(context.Context, *gitRunner, RepoInfo) (GitFlowConfig, error)
	initGitFlow          func(context.Context, *gitService, RepoInfo, GitFlowConfig) error
	startGitFlow         func(context.Context, *gitService, RepoInfo, GitFlowConfig, GitFlowKind, string) error
	finishGitFlow        func(context.Context, *gitService, RepoInfo, GitFlowConfig, GitFlowKind, string) error
	cloneRepo            func(context.Context, *gitRunner, CloneRequest, func(string)) (RepoInfo, error)
	probeCloneSource     func(context.Context, *gitRunner, string) ([]string, error)
	mergeWithOptions     func(context.Context, *gitService, RepoInfo, string, MergeOptions) error
	stashPush            func(context.Context, *gitService, RepoInfo, StashOptions) error
	createBranchEx       func(context.Context, *gitService, RepoInfo, string, string, bool) error
	deleteBranch         func(context.Context, *gitService, RepoInfo, string, bool) error
	deleteRemoteBranch   func(context.Context, *gitService, RepoInfo, string, string) error
	deleteTag            func(context.Context, *gitService, RepoInfo, string) error
	deleteTagRemote      func(context.Context, *gitService, RepoInfo, string, string) error
	pushTag              func(context.Context, *gitService, RepoInfo, string, string, bool) error
	discard              func(context.Context, *gitService, RepoInfo, []string) error
	updateSubmodule      func(context.Context, *gitService, RepoInfo, string) error
	stashStagedSupported func(context.Context, *gitRunner) (bool, error)
	initRepo             func(context.Context, *gitRunner, string) error
	startWatcher         func(context.Context, RepoInfo, int, func(), func(error)) (<-chan struct{}, func(), error)
	chooseDir            func() (string, bool)
	quitApp              func()
}

func defaultAppHooks() appHooks {
	return appHooks{
		openRepo:           openRepo,
		loadMeta:           loadMeta,
		loadHistory:        loadHistory,
		loadDiffPatch:      loadDiffPatch,
		loadAuthorIdentity: readAuthorIdentity,
		loadCommitTemplate: readCommitTemplate,
		headMessage: func(ctx context.Context, svc *gitService, rr RepoInfo) (string, error) {
			return svc.HeadMessage(ctx, rr)
		},
		loadCommitDetail: loadCommitDetail,
		loadStashDetail:  loadStashDetail,
		verifyCommit:     verifyCommitObject,
		searchAll:        loadSearchAll,
		searchPaths:      loadSearchPaths,
		loadFileDiff:     loadFileDiff,
		continueOp: func(ctx context.Context, svc *gitService, rr RepoInfo, op string) error {
			return svc.ContinueOp(ctx, rr, op)
		},
		abortOp: func(ctx context.Context, svc *gitService, rr RepoInfo, op string) error {
			return svc.AbortOp(ctx, rr, op)
		},
		skipOp: func(ctx context.Context, svc *gitService, rr RepoInfo, op string) error {
			return svc.SkipOp(ctx, rr, op)
		},
		createTag: func(ctx context.Context, svc *gitService, rr RepoInfo, o TagOptions) error {
			return svc.CreateTag(ctx, rr, o)
		},
		resetCommit: func(ctx context.Context, svc *gitService, rr RepoInfo, rev, mode string) error {
			return svc.Reset(ctx, rr, rev, mode)
		},
		fetchWithOptions: func(ctx context.Context, svc *gitService, rr RepoInfo, o FetchOptions) error {
			return svc.FetchWithOptions(ctx, rr, o)
		},
		pullWithOptions: func(ctx context.Context, svc *gitService, rr RepoInfo, req PullRequest) error {
			return svc.PullWithOptions(ctx, rr, req)
		},
		pushWithOptions: func(ctx context.Context, svc *gitService, rr RepoInfo, req PushRequest) error {
			return svc.PushWithOptions(ctx, rr, req)
		},
		remoteURLs: func(ctx context.Context, g *gitRunner, rr RepoInfo) (map[string]string, error) {
			return newGitService(g).RemoteURLs(ctx, rr)
		},
		addRemote: func(ctx context.Context, svc *gitService, rr RepoInfo, name, url string) error {
			return svc.AddRemote(ctx, rr, name, url)
		},
		removeRemote: func(ctx context.Context, svc *gitService, rr RepoInfo, name string) error {
			return svc.RemoveRemote(ctx, rr, name)
		},
		loadGitFlowConfig: func(ctx context.Context, g *gitRunner, rr RepoInfo) (GitFlowConfig, error) {
			return newGitService(g).ReadGitFlowConfig(ctx, rr)
		},
		initGitFlow: func(ctx context.Context, svc *gitService, rr RepoInfo, cfg GitFlowConfig) error {
			return svc.InitGitFlow(ctx, rr, cfg)
		},
		startGitFlow: func(ctx context.Context, svc *gitService, rr RepoInfo, cfg GitFlowConfig, kind GitFlowKind, suffix string) error {
			return svc.StartGitFlow(ctx, rr, cfg, kind, suffix)
		},
		finishGitFlow: func(ctx context.Context, svc *gitService, rr RepoInfo, cfg GitFlowConfig, kind GitFlowKind, branch string) error {
			return svc.FinishGitFlow(ctx, rr, cfg, kind, branch)
		},
		cloneRepo: func(ctx context.Context, g *gitRunner, req CloneRequest, onProgress func(string)) (RepoInfo, error) {
			return cloneGitRepository(ctx, g, req, onProgress)
		},
		probeCloneSource: func(ctx context.Context, g *gitRunner, url string) ([]string, error) {
			return probeCloneSource(ctx, g, url)
		},
		mergeWithOptions: func(ctx context.Context, svc *gitService, rr RepoInfo, rev string, o MergeOptions) error {
			return svc.Merge(ctx, rr, rev, o)
		},
		stashPush: func(ctx context.Context, svc *gitService, rr RepoInfo, o StashOptions) error {
			return svc.StashPush(ctx, rr, o)
		},
		createBranchEx: func(ctx context.Context, svc *gitService, rr RepoInfo, name, start string, checkout bool) error {
			return svc.CreateBranchEx(ctx, rr, name, start, checkout)
		},
		deleteBranch: func(ctx context.Context, svc *gitService, rr RepoInfo, name string, force bool) error {
			return svc.DeleteBranch(ctx, rr, name, force)
		},
		deleteRemoteBranch: func(ctx context.Context, svc *gitService, rr RepoInfo, remote, branch string) error {
			return svc.DeleteRemoteBranch(ctx, rr, remote, branch)
		},
		deleteTag: func(ctx context.Context, svc *gitService, rr RepoInfo, name string) error {
			return svc.DeleteTag(ctx, rr, name)
		},
		deleteTagRemote: func(ctx context.Context, svc *gitService, rr RepoInfo, remote, name string) error {
			return svc.DeleteTagRemote(ctx, rr, remote, name)
		},
		pushTag: func(ctx context.Context, svc *gitService, rr RepoInfo, remote, name string, force bool) error {
			return svc.PushTag(ctx, rr, remote, name, force)
		},
		discard: func(ctx context.Context, svc *gitService, rr RepoInfo, paths []string) error {
			return svc.Discard(ctx, rr, paths)
		},
		updateSubmodule: func(ctx context.Context, svc *gitService, rr RepoInfo, subPath string) error {
			return svc.UpdateSubmodule(ctx, rr, subPath)
		},
		stashStagedSupported: func(ctx context.Context, g *gitRunner) (bool, error) {
			return g.supportsStashStaged(ctx)
		},
		initRepo:     initGitRepo,
		startWatcher: startRepoWatcher,
		chooseDir:    chooseDirDialog,
		quitApp:      mygo.App.Quit,
	}
}

// metaKey, logKey, detailKey and diffKey are the inputs whose change starts a
// new background fetch. Every one carries the repository generation so a late
// answer can never be shown for another repository.
type metaKey struct {
	RepoGen, Rev int
}

type logKey struct {
	RepoGen int
	Query   HistoryQuery
	Limit   int
	Rev     int
	Enabled bool
}

type detailKey struct {
	RepoGen int
	Hash    string
}

type stashKey struct {
	RepoGen  int
	Selector string
	Hash     string
}

type diffKey struct {
	RepoGen int
	Rev     int
	Request DiffRequest
}

// identityKey carries the repository generation and the explicit identity
// revision: ordinary meta refreshes must not start a new git process.
type identityKey struct {
	RepoGen int
	Rev     int
}

type app struct {
	cfg       Config
	saver     *configSaver
	runner    *gitRunner
	svc       *gitService
	diffCache *diffCache
	scheduler *refreshScheduler
	clock     schedulerClock
	themeDark func() bool

	backgroundCtx    context.Context
	cancelBackground context.CancelFunc
	repoCtx          context.Context
	cancelRepo       context.CancelFunc

	repoPath             *ui.Signal[string]
	repoInfo             *ui.Signal[RepoInfo]
	openRepos            *ui.Signal[[]string]
	repoGen              *ui.Signal[int]
	refreshRev           *ui.Signal[int]
	openBusy             *ui.Signal[bool]
	openTarget           *ui.Signal[string]
	busyCount            *ui.Signal[int]
	busyLabel            *ui.Signal[string]
	busyVisible          *ui.Signal[bool]
	busyNetwork          *ui.Signal[bool]
	busyCanceling        *ui.Signal[bool]
	recentRepos          *ui.Signal[[]string]
	cancelNetwork        context.CancelFunc
	sidebarPick          *ui.Signal[string]
	sidebarFilter        *ui.Signal[string]
	logQuery             *ui.Signal[string]
	historyRef           *ui.Signal[string]
	historyAllBranches   *ui.Signal[bool]
	historyShowRemote    *ui.Signal[bool]
	historyOrder         *ui.Signal[HistoryOrder]
	historyAuthor        *ui.Signal[string]
	logLimit             *ui.Signal[int]
	search               *searchViewState
	selectedCommit       *ui.Signal[string]
	selectedText         *ui.Signal[string]
	selectedWCFile       *ui.Signal[string]
	selectedDetFile      *ui.Signal[string]
	diffLayout           *ui.Signal[string]
	workcopyFilter       *ui.Signal[string]
	workcopySort         *ui.Signal[string]
	workcopyViewMode     *ui.Signal[string]
	workcopyQuery        *ui.Signal[string]
	workcopyCollapsed    *ui.Signal[map[string]bool]
	pushImmediately      *ui.Signal[bool]
	identityRev          *ui.Signal[int]
	commitFocusSeq       *ui.Signal[int]
	sidebarWidth         *ui.Signal[float32]
	historySplit         *ui.Signal[float32]
	workcopySplit        *ui.Signal[float32]
	commitMessage        *ui.Signal[string]
	recentCommitMessages *ui.Signal[[]string]
	amend                *ui.Signal[bool]
	errorDialogOpen      *ui.Signal[bool]
	errorDialog          *ui.Signal[dialogSpec]
	lastNotice           *ui.Signal[string]
	watchStop            func()
	watchSeq             int
	openSeq              int
	activeWrite          bool
	tabs                 map[string]*repoTab
	tabToken             int
	writeOwnerPath       string
	writeOwnerToken      int
	restoreQueue         []string
	restoreTarget        string
	restoring            bool

	sidebarCollapsed *ui.Signal[map[string]bool]
	repoTabScroll    *ui.ScrollState

	ctx          *ui.Context
	postFn       func(func())
	persist      func(Config)
	hooks        appHooks
	configNotice configNotice

	startupPending    bool
	visInit           bool
	windowHidden      bool
	windowActive      bool
	splitInit         bool
	busySeq           int
	commitFocusSeen   int
	commitTemplateSeq int
}

// realSchedulerClock is the production clock behind the refresh scheduler and
// the 150 ms busy delay.
type realSchedulerClock struct{}

func (realSchedulerClock) AfterFunc(d time.Duration, fn func()) schedulerTimer {
	return time.AfterFunc(d, fn)
}

func initGitRepo(ctx context.Context, g *gitRunner, dir string) error {
	dir = filepath.Clean(dir)
	_, err := g.run(ctx, gitRequest{
		Dir:         filepath.Dir(dir),
		Op:          "init",
		Kind:        kindLocalWrite,
		Args:        []string{"init", dir},
		Timeout:     60 * time.Second,
		OutputLimit: maxStructuredOut,
	})
	return err
}

func chooseDirDialog() (string, bool) {
	got, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:             "选择仓库目录",
		Directory:         true,
		CreateDirectories: true,
	})
	if err != nil || len(got) == 0 {
		return "", false
	}
	return got[0], true
}

func newApp(cfg Config, saver *configSaver, runner *gitRunner, svc *gitService, clock schedulerClock) *app {
	cfg = normalizeConfig(cfg)
	if clock == nil {
		clock = realSchedulerClock{}
	}
	if runner == nil {
		runner = newGitRunner()
	}
	if svc == nil {
		svc = newGitService(runner)
	}
	a := &app{
		cfg:       cfg,
		saver:     saver,
		runner:    runner,
		svc:       svc,
		clock:     clock,
		diffCache: newDiffCache(),
		themeDark: func() bool { return false },
	}
	a.hooks = defaultAppHooks()
	a.backgroundCtx, a.cancelBackground = context.WithCancel(context.Background())

	a.repoPath = ui.NewSignal("")
	a.repoInfo = ui.NewSignal(RepoInfo{})
	a.openRepos = ui.NewSignalFunc([]string{}, slices.Equal)
	a.tabs = map[string]*repoTab{}
	a.repoGen = ui.NewSignal(0)
	a.refreshRev = ui.NewSignal(0)
	a.openBusy = ui.NewSignal(false)
	a.openTarget = ui.NewSignal("")
	a.busyCount = ui.NewSignal(0)
	a.busyLabel = ui.NewSignal("")
	a.busyVisible = ui.NewSignal(false)
	a.busyNetwork = ui.NewSignal(false)
	a.busyCanceling = ui.NewSignal(false)
	a.recentRepos = ui.NewSignalFunc(append([]string{}, cfg.RecentRepos...), slices.Equal)
	a.sidebarPick = ui.NewSignal("")
	a.sidebarFilter = ui.NewSignal("")
	a.logQuery = ui.NewSignal("")
	a.historyRef = ui.NewSignal("")
	a.historyAllBranches = ui.NewSignal(true)
	a.historyShowRemote = ui.NewSignal(cfg.HistoryShowRemote)
	a.historyOrder = ui.NewSignal(historyOrderFromConfig(cfg.HistoryOrder))
	a.historyAuthor = ui.NewSignal("")
	a.logLimit = ui.NewSignal(400)
	a.search = newSearchViewState()
	a.selectedCommit = ui.NewSignal("")
	a.selectedText = ui.NewSignal("")
	a.selectedWCFile = ui.NewSignal("")
	a.selectedDetFile = ui.NewSignal("")
	a.diffLayout = ui.NewSignal(cfg.DiffLayout)
	a.workcopyFilter = ui.NewSignal(workcopyFilterAll)
	a.workcopySort = ui.NewSignal(workcopySortPath)
	a.workcopyViewMode = ui.NewSignal(workcopyViewTree)
	a.workcopyQuery = ui.NewSignal("")
	a.workcopyCollapsed = ui.NewSignalFunc(map[string]bool{}, mapsEqual)
	a.pushImmediately = ui.NewSignal(false)
	a.identityRev = ui.NewSignal(0)
	a.commitFocusSeq = ui.NewSignal(0)
	sidebar, historyPercent, workcopyPercent := splitsFromConfig(cfg)
	a.sidebarWidth = ui.NewSignal(sidebar)
	a.historySplit = ui.NewSignal(historyPercent)
	a.workcopySplit = ui.NewSignal(workcopyPercent)
	a.commitMessage = ui.NewSignal("")
	a.recentCommitMessages = ui.NewSignalFunc(append([]string{}, cfg.RecentCommitMessages...), slices.Equal)
	a.amend = ui.NewSignal(false)
	a.errorDialogOpen = ui.NewSignal(false)
	a.errorDialog = ui.NewSignal(dialogSpec{})
	a.lastNotice = ui.NewSignal("")
	a.sidebarCollapsed = ui.NewSignalFunc(map[string]bool{}, mapsEqual)
	a.repoTabScroll = ui.NewScrollState()

	a.persist = func(old Config) {
		if a.saver != nil {
			a.saver.Set(old)
		}
	}
	a.scheduler = newRefreshScheduler(clock,
		time.Duration(cfg.Watch.DebounceMs)*time.Millisecond,
		time.Duration(cfg.Watch.MaxWaitMs)*time.Millisecond,
		func(fn func()) { a.post(fn) },
		a.onSchedulerRefresh)
	return a
}

func mapsEqual(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

// post hands fn to the window's main thread. A test may replace it with a
// queue of its own; without a window the callback runs inline.
func (a *app) post(fn func()) {
	if a.postFn != nil {
		a.postFn(fn)
		return
	}
	if a.ctx != nil {
		a.ctx.Post(fn)
		return
	}
	fn()
}

func (a *app) onSchedulerRefresh(refreshReason) {
	a.refreshRev.Set(a.refreshRev.Peek() + 1)
}

// start marks the app as ready for its one startup pass: the root view's first
// watch then shows the config notice and tries to restore the last repository.
func (a *app) start() {
	a.startupPending = true
}

func (a *app) shutdown() {
	a.stopWatcher()
	if a.cancelRepo != nil {
		a.cancelRepo()
		a.cancelRepo = nil
	}
	if a.cancelBackground != nil {
		a.cancelBackground()
	}
	if a.cancelNetwork != nil {
		a.cancelNetwork()
		a.cancelNetwork = nil
	}
	a.openSeq++
	if a.saver != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		_ = a.saver.Close(ctx)
	}
}

// --- settings helpers -------------------------------------------------------

// addRecentRepo cleans cfg's list by the config rules, puts root first and
// makes it lastRepo. Other fields are left alone.
func addRecentRepo(cfg Config, root string) Config {
	root = strings.TrimSpace(root)
	if root == "" {
		return cfg
	}
	root = filepath.Clean(root)
	recent := make([]string, 0, 10)
	recent = append(recent, root)
	recent = append(recent, cfg.RecentRepos...)
	cfg.RecentRepos = cleanRecentRepos(recent)
	cfg.LastRepo = root
	return cfg
}

// removeRecentRepo removes root from the recent list and clears lastRepo when
// it pointed at root. Other fields are left alone.
func removeRecentRepo(cfg Config, root string) Config {
	root = strings.TrimSpace(root)
	if root == "" {
		return cfg
	}
	root = filepath.Clean(root)
	kept := make([]string, 0, len(cfg.RecentRepos))
	for _, repo := range cfg.RecentRepos {
		repo = strings.TrimSpace(repo)
		if repo == "" {
			continue
		}
		repo = filepath.Clean(repo)
		if repo == root {
			continue
		}
		kept = append(kept, repo)
	}
	cfg.RecentRepos = cleanRecentRepos(kept)
	if cfg.LastRepo != "" && filepath.Clean(cfg.LastRepo) == root {
		cfg.LastRepo = ""
	}
	return cfg
}

// moveRecentRepoToFront pins an existing recent repository without changing
// which repository the next launch restores.
func moveRecentRepoToFront(cfg Config, root string) Config {
	root = strings.TrimSpace(root)
	if root == "" {
		return cfg
	}
	root = filepath.Clean(root)
	found := false
	for _, repo := range cfg.RecentRepos {
		if filepath.Clean(strings.TrimSpace(repo)) == root {
			found = true
			break
		}
	}
	if !found {
		return cfg
	}
	recent := make([]string, 0, len(cfg.RecentRepos)+1)
	recent = append(recent, root)
	for _, repo := range cfg.RecentRepos {
		if filepath.Clean(strings.TrimSpace(repo)) != root {
			recent = append(recent, repo)
		}
	}
	cfg.RecentRepos = cleanRecentRepos(recent)
	return cfg
}

func (a *app) saveConfig(cfg Config) {
	a.cfg = cfg
	if a.persist != nil {
		a.persist(cfg)
	}
}

func (a *app) rememberRepo(root string) {
	cfg := addRecentRepo(a.cfg, root)
	a.recentRepos.Set(append([]string{}, cfg.RecentRepos...))
	a.saveConfig(cfg)
}

func (a *app) forgetRecentRepo(root string) {
	cfg := removeRecentRepo(a.cfg, root)
	a.recentRepos.Set(append([]string{}, cfg.RecentRepos...))
	if a.restoring {
		a.cfg = cfg
		return
	}
	a.saveConfig(cfg)
}

func (a *app) pinRecentRepo(root string) {
	cfg := moveRecentRepoToFront(a.cfg, root)
	a.recentRepos.Set(append([]string{}, cfg.RecentRepos...))
	a.saveConfig(cfg)
}

// --- notifications and error specs -----------------------------------------

func (a *app) notify(text string, typ ant.Status) {
	a.lastNotice.Set(text)
	ctx := a.ctx
	a.post(func() {
		if ctx == nil || a.ctx == nil {
			return
		}
		ant.Message(text, ant.MessageType(typ))
	})
}

func (a *app) notifyInfo(text string)    { a.notify(text, ant.StatusInfo) }
func (a *app) notifySuccess(text string) { a.notify(text, ant.StatusSuccess) }
func (a *app) notifyWarning(text string) { a.notify(text, ant.StatusWarning) }

func gitErrorKind(err error) (ErrorKind, bool) {
	var ge *GitError
	if errors.As(err, &ge) {
		return ge.Kind, true
	}
	return ErrGit, false
}

func rawGitError(err error) string {
	var ge *GitError
	if errors.As(err, &ge) {
		cmd := "git"
		if len(ge.Args) > 0 {
			cmd += " " + strings.Join(ge.Args, " ")
		}
		if strings.TrimSpace(ge.Stderr) == "" {
			return cmd
		}
		return cmd + "\n" + strings.TrimRight(ge.Stderr, "\n")
	}
	return err.Error()
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// describeAppError builds the error dialog's text for a failed action.
func describeAppError(action string, err error, repoPath string) dialogSpec {
	return explainGitError(action, err, repoPath)
}

func quotePath(p string) string {
	if strings.ContainsAny(p, " \t\"'") {
		return "\"" + strings.ReplaceAll(p, "\"", "\\\"") + "\""
	}
	return p
}

func (a *app) showErrorDialog(action string, err error) {
	spec := describeAppError(action, err, a.repoPath.Peek())
	if spec.Title == "" {
		return
	}
	a.errorDialog.Set(spec)
	a.errorDialogOpen.Set(true)
}

func (a *app) showPathError(action, path string, err error) {
	spec := describeAppError(action, err, path)
	if spec.Title == "" {
		return
	}
	a.errorDialog.Set(spec)
	a.errorDialogOpen.Set(true)
}

// --- opening repositories ---------------------------------------------------

func (a *app) openRepo(path string) {
	key := repoTabKey(path)
	if key != "" {
		if _, ok := a.tabs[key]; ok {
			a.activateTab(key)
			return
		}
	}
	a.beginOpen(path, false)
}

func (a *app) startupOpen(path string) {
	a.beginOpen(path, true)
}

func (a *app) beginOpen(path string, restore bool) {
	if a.openBusy.Peek() {
		return
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	path = filepath.Clean(path)
	a.openSeq++
	seq := a.openSeq
	a.openBusy.Set(true)
	a.openTarget.Set(path)
	ctx := a.backgroundCtx
	go func() {
		rr, err := a.hooks.openRepo(ctx, a.runner, path)
		a.post(func() { a.finishOpen(seq, path, restore, rr, err) })
	}()
}

func (a *app) finishOpen(seq int, path string, restore bool, rr RepoInfo, err error) {
	if seq != a.openSeq {
		return
	}
	a.openBusy.Set(false)
	a.openTarget.Set("")
	if err != nil {
		a.handleOpenFailure(path, restore, err)
		a.afterOpenAttempt(restore)
		return
	}
	a.acceptRepo(rr)
	a.afterOpenAttempt(restore)
}

// beginWatcherStart reserves a generation token before the hook runs in its
// goroutine. A stop or newer start invalidates any late post from an old one.
func (a *app) beginWatcherStart() int {
	a.watchSeq++
	return a.watchSeq
}

func (a *app) stopWatcher() {
	a.watchSeq++
	if a.watchStop != nil {
		a.watchStop()
		a.watchStop = nil
	}
}

func (a *app) startWatcher(ctx context.Context, gen int, rr RepoInfo, seq int) {
	onChange := func() {
		a.post(func() {
			if a.repoGen.Peek() != gen {
				return
			}
			a.scheduler.Event(gen)
		})
	}
	var unavailableOnce bool
	onUnavailable := func(error) {
		a.post(func() {
			if a.repoGen.Peek() != gen || ctx.Err() != nil ||
				seq != a.watchSeq || a.cfg.Watch.DebounceMs <= 0 || unavailableOnce {
				return
			}
			unavailableOnce = true
			a.notifyInfo("文件监听不可用，请在改动后手动刷新")
		})
	}
	_, stop, err := a.hooks.startWatcher(ctx, rr, 10000, onChange, onUnavailable)
	if err != nil {
		onUnavailable(err)
		return
	}
	a.post(func() {
		if a.repoGen.Peek() != gen || ctx.Err() != nil ||
			seq != a.watchSeq || a.cfg.Watch.DebounceMs <= 0 {
			if stop != nil {
				stop()
			}
			return
		}
		a.watchStop = stop
	})
}

// isNotRepoFailure reports the two open failures that mean the recorded path
// is no longer a usable repository.
func isNotRepoFailure(err error) bool {
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	if kind, ok := gitErrorKind(err); ok && kind == ErrNotRepo {
		return true
	}
	return false
}

func (a *app) handleOpenFailure(path string, restore bool, err error) {
	if kind, ok := gitErrorKind(err); ok && kind == ErrCanceled {
		return
	}
	kind, _ := gitErrorKind(err)
	if kind == ErrUnsafeRepo || kind == ErrGitMissing || kind == ErrGitOld {
		a.showPathError("打开仓库", path, err)
		return
	}
	if errors.Is(err, os.ErrNotExist) {
		if restore {
			a.forgetRecentRepo(path)
		}
		a.notifyInfo("仓库路径不存在：" + path)
		return
	}
	if kind == ErrNotRepo {
		if restore {
			a.forgetRecentRepo(path)
		}
		a.notifyInfo("无法打开仓库：" + path + " 不是 Git 工作区")
		return
	}
	a.notifyInfo("无法打开仓库：" + firstLine(err.Error()))
}

// initRepo opens a chosen directory, initialising it first only when it
// exists and is not already part of a repository.
func (a *app) initRepo(path string) {
	if a.openBusy.Peek() {
		return
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	path = filepath.Clean(path)
	a.openSeq++
	seq := a.openSeq
	a.openBusy.Set(true)
	a.openTarget.Set(path)
	ctx := a.backgroundCtx
	go func() {
		already := false
		rr, err := a.hooks.openRepo(ctx, a.runner, path)
		if err == nil {
			already = true
		} else if kind, _ := gitErrorKind(err); kind == ErrNotRepo {
			if st, statErr := os.Stat(path); statErr == nil && st.IsDir() {
				if initErr := a.hooks.initRepo(ctx, a.runner, path); initErr != nil {
					err = initErr
				} else {
					rr, err = a.hooks.openRepo(ctx, a.runner, path)
				}
			}
		}
		a.post(func() { a.finishInit(seq, path, already, rr, err) })
	}()
}

func (a *app) finishInit(seq int, path string, already bool, rr RepoInfo, err error) {
	if seq != a.openSeq {
		return
	}
	a.openBusy.Set(false)
	a.openTarget.Set("")
	if err != nil {
		if kind, ok := gitErrorKind(err); ok && kind == ErrCanceled {
			return
		}
		a.showPathError("初始化仓库", path, err)
		return
	}
	a.acceptRepo(rr)
	if already {
		a.notifyInfo("这是一个已有仓库，已直接打开")
	} else {
		a.notifySuccess("已初始化仓库")
	}
}

func (a *app) chooseAndOpen() {
	path, ok := a.hooks.chooseDir()
	if !ok {
		return
	}
	a.openRepo(path)
}

func (a *app) chooseAndInit() {
	path, ok := a.hooks.chooseDir()
	if !ok {
		return
	}
	a.initRepo(path)
}

// --- asynchronous loaders ---------------------------------------------------

// newMetaAsync must be called while a view component is being made. The
// returned async belongs to that component: one repository generation gets
// one meta value, and rev changes keep the old snapshot until the next lands.
func (a *app) newMetaAsync() *ui.Async[Meta] {
	rr := a.repoInfo.Peek()
	return ui.NewAsync(
		func() metaKey {
			return metaKey{RepoGen: a.repoGen.Get(), Rev: a.refreshRev.Get()}
		},
		func(fctx context.Context, key metaKey) (Meta, error) {
			defer func() {
				a.post(func() { a.scheduler.Complete(key.RepoGen) })
			}()
			if rr.Root == "" {
				return Meta{}, nil
			}
			return a.hooks.loadMeta(fctx, a.runner, rr)
		},
	)
}

func historyOrderFromConfig(order string) HistoryOrder {
	if order == "ancestor" {
		return HistoryAncestorOrder
	}
	return HistoryDateOrder
}

func historyQueryFor(m Meta, allBranches bool, ref string, showRemote bool, order HistoryOrder) HistoryQuery {
	q := HistoryQuery{Order: order}
	if allBranches {
		q.Scope = HistoryAllBranches
		q.ShowRemote = showRemote
		return q
	}
	if ref != "" {
		q.Scope, q.Ref = HistoryRef, ref
		return q
	}
	q.Scope = HistoryCurrentBranch
	if m.Branch.Detached || m.Branch.Name == "" {
		q.Ref = "HEAD"
	} else {
		q.Ref = m.Branch.Name
	}
	return q
}

func (a *app) currentHistoryQuery(m Meta) HistoryQuery {
	return historyQueryFor(m, a.historyAllBranches.Peek(), a.historyRef.Peek(),
		a.historyShowRemote.Peek(), a.historyOrder.Peek())
}

// newLogAsync belongs to the same view component as meta. It never runs
// git log for an unborn repository. The author search is intentionally not
// part of the key: it filters rows already loaded by this query.
func (a *app) newLogAsync(meta *ui.Async[Meta]) *ui.Async[LogModel] {
	rr := a.repoInfo.Peek()
	return ui.NewAsync(
		func() logKey {
			m := meta.Get()
			gen := a.repoGen.Get()
			if !m.Branch.HasHead {
				return logKey{RepoGen: gen}
			}
			q := historyQueryFor(m, a.historyAllBranches.Get(), a.historyRef.Get(),
				a.historyShowRemote.Get(), a.historyOrder.Get())
			q.Author = ""
			limit := a.logLimit.Get()
			if limit < 400 {
				limit = 400
			}
			return logKey{RepoGen: gen, Query: q, Limit: limit, Rev: a.refreshRev.Get(), Enabled: true}
		},
		func(fctx context.Context, key logKey) (LogModel, error) {
			if !key.Enabled || rr.Root == "" {
				return LogModel{}, nil
			}
			return a.hooks.loadHistory(fctx, a.runner, rr, key.Query, key.Limit, key.RepoGen)
		},
	)
}

// newCommitDetailAsync loads the file list of one immutable commit. Its key
// has no rev: a commit's detail does not change when the work tree does.
func (a *app) newCommitDetailAsync(commit Commit) *ui.Async[CommitDetail] {
	rr := a.repoInfo.Peek()
	return ui.NewAsync(
		func() detailKey {
			return detailKey{RepoGen: a.repoGen.Get(), Hash: commit.Hash}
		},
		func(fctx context.Context, key detailKey) (CommitDetail, error) {
			return a.hooks.loadCommitDetail(fctx, a.runner, rr, commit)
		},
	)
}

// newStashDetailAsync loads one stash's file list and base commit. The key
// carries the selector and immutable stash hash: adding or dropping another
// stash can move the selector, and a late answer for the old stash must not
// be shown for the new one.
func (a *app) newStashDetailAsync(st Stash) *ui.Async[StashDetail] {
	rr := a.repoInfo.Peek()
	return ui.NewAsync(
		func() stashKey {
			return stashKey{RepoGen: a.repoGen.Get(), Selector: st.Selector, Hash: st.Hash}
		},
		func(fctx context.Context, key stashKey) (StashDetail, error) {
			if rr.Root == "" {
				return StashDetail{}, nil
			}
			return a.hooks.loadStashDetail(fctx, a.runner, rr, st)
		},
	)
}

// newFileDiffAsync loads one file's two sides. refreshRev is part of the key,
// so a refresh asks again; the selection identity (FileDiff.Key) does not
// change. The app owns the LRU text cache.
func (a *app) newFileDiffAsync(req DiffRequest) *ui.Async[FileDiff] {
	rr := a.repoInfo.Peek()
	return ui.NewAsync(
		func() diffKey {
			return diffKey{RepoGen: a.repoGen.Get(), Rev: a.refreshRev.Get(), Request: req}
		},
		func(fctx context.Context, key diffKey) (FileDiff, error) {
			return a.hooks.loadFileDiff(fctx, a.runner, rr, key.Request, key.RepoGen, key.Rev, a.diffCache)
		},
	)
}

// newDiffPatchAsync loads the actionable unified patch for the same request as
// newFileDiffAsync. It is separate because only working-tree text patches can
// be staged/discarded by hunk; the read-only FileDiff covers every source.
func (a *app) newDiffPatchAsync(req DiffRequest) *ui.Async[DiffPatch] {
	rr := a.repoInfo.Peek()
	return ui.NewAsync(
		func() diffKey {
			return diffKey{RepoGen: a.repoGen.Get(), Rev: a.refreshRev.Get(), Request: req}
		},
		func(fctx context.Context, key diffKey) (DiffPatch, error) {
			return a.hooks.loadDiffPatch(fctx, a.runner, rr, key.Request)
		},
	)
}

// authorIdentityState is what the commit box shows: an identity, the explicit
// "not configured" sentinel of readAuthorIdentity, or any other failure. Only
// the sentinel may be worded as "unconfigured".
type authorIdentityState struct {
	Identity     AuthorIdentity
	Unconfigured bool
	Failed       string
	Loading      bool
}

// newAuthorIdentityAsync reads the author identity behind its own key. It is
// deliberately not part of meta: a status refresh must not spawn git.
func (a *app) newAuthorIdentityAsync() *ui.Async[authorIdentityState] {
	rr := a.repoInfo.Peek()
	return ui.NewAsync(
		func() identityKey {
			return identityKey{RepoGen: a.repoGen.Get(), Rev: a.identityRev.Get()}
		},
		func(fctx context.Context, key identityKey) (authorIdentityState, error) {
			if rr.Root == "" {
				return authorIdentityState{}, nil
			}
			id, err := a.hooks.loadAuthorIdentity(fctx, a.runner, rr)
			if err != nil {
				if errors.Is(err, errAuthorIdentityUnconfigured) {
					return authorIdentityState{Unconfigured: true}, nil
				}
				return authorIdentityState{Failed: readableError(err)}, nil
			}
			return authorIdentityState{Identity: id}, nil
		},
	)
}

// reloadAuthorIdentity refreshes the identity read after git config changes
// (for example from the settings dialog) without reloading the whole meta.
func (a *app) reloadAuthorIdentity() {
	a.identityRev.Set(a.identityRev.Peek() + 1)
}

// --- write helper -----------------------------------------------------------

func writeActionName(op string) string {
	switch op {
	case "stage":
		return "暂存"
	case "unstage":
		return "取消暂存"
	case "discard":
		return "丢弃改动"
	case "delete-untracked":
		return "删除文件"
	case "commit":
		return "提交"
	case "fetch":
		return "获取"
	case "pull":
		return "拉取"
	case "push":
		return "推送"
	case "checkout":
		return "检出"
	case "merge":
		return "合并"
	case "rebase":
		return "变基"
	case "cherry-pick":
		return "拣选"
	case "revert":
		return "回退"
	case "reset":
		return "重置"
	case "tag":
		return "创建标签"
	case "tag-delete":
		return "删除标签"
	case "stash":
		return "贮藏"
	case "create-branch":
		return "创建分支"
	case "delete-branch":
		return "删除分支"
	case "stash-apply":
		return "应用贮藏"
	case "stash-pop":
		return "弹出贮藏"
	case "stash-drop":
		return "删除贮藏"
	case "init":
		return "初始化仓库"
	case "clone":
		return "克隆仓库"
	case "remote-add":
		return "添加远端"
	case "remote-remove":
		return "移除远端"
	case "gitflow-init":
		return "初始化 Git Flow"
	case "gitflow-start":
		return "创建 Git Flow 分支"
	case "gitflow-finish":
		return "完成 Git Flow 分支"
	case "hunk-stage":
		return "暂存差异块"
	case "hunk-unstage":
		return "取消暂存差异块"
	case "hunk-discard":
		return "丢弃差异块"
	default:
		return op
	}
}

// runWrite runs one serialised repository write on a goroutine. It checks busy
// on the UI thread, turns busy signals on in the same frame, and returns to
// the UI thread with the result: success callback, one scheduler refresh (a
// failure may change the work tree too) and the matching notice.
func (a *app) runWrite(op, label string, network bool, onSuccess func(), fn func(context.Context) error) {
	a.runWriteWithResult(op, label, network, onSuccess, nil, fn)
}

// runWriteResult is runWrite for writes whose completion still belongs to a
// dialog after its activation changed. onResult always receives the real
// error and whether the initiating activation is still current; it is
// responsible for the notice in that case. Normal runWrite callbacks keep
// their strict same-activation gate so stale UI state is never mutated.
func (a *app) runWriteResult(op, label string, network bool, onResult func(err error, sameActivation bool), fn func(context.Context) error) {
	a.runWriteWithResult(op, label, network, nil, onResult, fn)
}

func (a *app) runWriteWithResult(op, label string, network bool, onSuccess func(), onResult func(error, bool), fn func(context.Context) error) {
	a.runWriteWithTimeout(op, label, network, networkTimeout, onSuccess, onResult, fn)
}

// runWriteWithTimeout is runWriteWithResult for operations with their own
// deadline, such as the 600 s clone. A network timeout remains cancelable
// through a.cancelNetwork and has no other special path.
func (a *app) runWriteWithTimeout(op, label string, network bool, timeout time.Duration,
	onSuccess func(), onResult func(error, bool), fn func(context.Context) error) {
	if a.busyCount.Peek() > 0 {
		return
	}
	ownerPath := repoTabKey(a.repoPath.Peek())
	ownerToken := a.tabToken
	base := a.backgroundCtx
	a.busySeq++
	seq := a.busySeq
	a.activeWrite = true
	a.writeOwnerPath = ownerPath
	a.writeOwnerToken = ownerToken
	a.busyCount.Set(1)
	a.busyLabel.Set(label)
	a.busyVisible.Set(false)
	a.busyNetwork.Set(network)
	a.busyCanceling.Set(false)
	a.cancelNetwork = nil

	ctx := base
	if network {
		if timeout <= 0 {
			timeout = networkTimeout
		}
		nctx, cancel := context.WithTimeout(base, timeout)
		ctx = nctx
		a.cancelNetwork = cancel
	}
	timer := a.clock.AfterFunc(150*time.Millisecond, func() {
		a.post(func() {
			if a.busySeq == seq && a.busyCount.Peek() > 0 {
				a.busyVisible.Set(true)
			}
		})
	})

	go func() {
		err := fn(ctx)
		a.post(func() {
			a.finishWrite(seq, ownerPath, ownerToken, op, network, onSuccess, onResult, timer, err)
		})
	}()
}

func (a *app) finishWrite(seq int, ownerPath string, ownerToken int, op string, network bool, onSuccess func(), onResult func(error, bool), timer schedulerTimer, err error) {
	if timer != nil {
		timer.Stop()
	}
	if seq != a.busySeq {
		return
	}
	a.busyCount.Set(0)
	a.busyVisible.Set(false)
	a.busyLabel.Set("")
	a.busyNetwork.Set(false)
	a.busyCanceling.Set(false)
	a.activeWrite = false
	a.writeOwnerPath = ""
	a.writeOwnerToken = 0
	if network {
		if a.cancelNetwork != nil {
			a.cancelNetwork()
		}
		a.cancelNetwork = nil
	}
	currentPath := repoTabKey(a.repoPath.Peek())
	belongsCurrent := currentPath == ownerPath
	sameActivation := belongsCurrent && a.tabToken == ownerToken
	if onResult != nil {
		onResult(err, sameActivation)
	} else if err != nil {
		kind, _ := gitErrorKind(err)
		if errors.Is(err, context.Canceled) {
			kind = ErrCanceled
		} else if errors.Is(err, context.DeadlineExceeded) {
			kind = ErrTimeout
		}
		if belongsCurrent {
			switch kind {
			case ErrCanceled:
				a.notifyInfo("已取消")
			case ErrConflict:
				a.notifyWarning("已产生冲突，请解决后提交或中止")
			case ErrNothingToDo:
				a.notifyInfo("没有可提交的改动")
			default:
				a.showErrorDialog(writeActionName(op), err)
			}
		} else if kind == ErrCanceled {
			a.notifyInfo("已取消")
		} else {
			a.notifyWarning(writeActionName(op) + "失败（" + filepath.Base(ownerPath) + "）：" + firstLine(err.Error()))
		}
	} else if sameActivation && onSuccess != nil {
		onSuccess()
	} else {
		a.notifySuccess(writeActionName(op) + "完成")
	}
	// A write belongs to its tab, not to a transient activation token. If its
	// tab is still visible, always refresh using the current generation, even
	// after A → B → A (the old token must never schedule against its old gen).
	if belongsCurrent {
		a.scheduler.Immediate(a.repoGen.Peek())
	} else if ownerPath != "" {
		if tab, ok := a.tabs[ownerPath]; ok {
			tab.AfterWrite = true
		}
	}
}

// notifyStaleWrite reports a completion after its activation or tab is no
// longer current. It only emits a notice: dialog inline errors and success
// mutations must not leak onto the newly active tab.
func (a *app) notifyStaleWrite(op, ownerPath string, err error) {
	if err == nil {
		a.notifySuccess(writeActionName(op) + "完成")
		return
	}
	kind, _ := gitErrorKind(err)
	if errors.Is(err, context.Canceled) {
		kind = ErrCanceled
	} else if errors.Is(err, context.DeadlineExceeded) {
		kind = ErrTimeout
	}
	if kind == ErrCanceled {
		a.notifyInfo("已取消")
		return
	}
	a.notifyWarning(writeActionName(op) + "失败（" + filepath.Base(ownerPath) + "）：" + firstLine(err.Error()))
}

// pushAfterCommit is the network step of the immediate-push two-phase task.
// Tests may replace it to observe the request and its context without a remote.
var pushAfterCommit = func(ctx context.Context, a *app, rr RepoInfo, req PushRequest) error {
	return a.svc.PushWithOptions(ctx, rr, req)
}

// runCommitThenPush runs a local commit and, only after it succeeded, a push
// in the same busy sequence. The commit has no cancel handle and no network
// timeout; the push phase alone is cancelable and gets its own 120 s deadline.
// Both steps keep busyCount at 1 so no other write can slip between them.
func (a *app) runCommitThenPush(commitFn func(context.Context) error, pushReq PushRequest, onCommitSuccess func()) {
	if a.busyCount.Peek() > 0 {
		return
	}
	ownerPath := repoTabKey(a.repoPath.Peek())
	ownerToken := a.tabToken
	rr := a.repoInfo.Peek()
	base := a.backgroundCtx
	a.busySeq++
	seq := a.busySeq
	a.activeWrite = true
	a.writeOwnerPath = ownerPath
	a.writeOwnerToken = ownerToken
	a.busyCount.Set(1)
	a.busyLabel.Set("提交中…")
	a.busyVisible.Set(false)
	a.busyNetwork.Set(false)
	a.busyCanceling.Set(false)
	a.cancelNetwork = nil

	timer := a.clock.AfterFunc(150*time.Millisecond, func() {
		a.post(func() {
			if a.busySeq == seq && a.busyCount.Peek() > 0 {
				a.busyVisible.Set(true)
			}
		})
	})

	go func() {
		err := commitFn(base)
		a.post(func() {
			if err != nil {
				a.finishWrite(seq, ownerPath, ownerToken, "commit", false, onCommitSuccess, nil, timer, err)
				return
			}
			a.beginCommitPushPhase(seq, ownerPath, ownerToken, rr, pushReq, onCommitSuccess, timer)
		})
	}()
}

// beginCommitPushPhase is the UI-thread callback that records the commit
// success and enters the push phase without clearing busy state.
func (a *app) beginCommitPushPhase(seq int, ownerPath string, ownerToken int, rr RepoInfo, pushReq PushRequest, onCommitSuccess func(), timer schedulerTimer) {
	if seq != a.busySeq {
		return
	}
	currentPath := repoTabKey(a.repoPath.Peek())
	belongsCurrent := currentPath == ownerPath
	sameActivation := belongsCurrent && a.tabToken == ownerToken
	if sameActivation {
		if onCommitSuccess != nil {
			onCommitSuccess()
		} else {
			a.notifySuccess("已提交")
		}
	} else {
		a.notifySuccess("提交完成")
	}
	if belongsCurrent {
		a.scheduler.Immediate(a.repoGen.Peek())
	} else if ownerPath != "" {
		if tab, ok := a.tabs[ownerPath]; ok {
			tab.AfterWrite = true
		}
	}

	nctx, cancel := context.WithTimeout(a.backgroundCtx, networkTimeout)
	a.busyLabel.Set("推送中…")
	a.busyNetwork.Set(true)
	a.busyCanceling.Set(false)
	a.cancelNetwork = cancel
	go func() {
		err := pushAfterCommit(nctx, a, rr, pushReq)
		a.post(func() { a.finishCommitPush(seq, ownerPath, ownerToken, timer, err) })
	}()
}

// finishCommitPush clears the shared busy state and reports only the push
// outcome: the commit already succeeded and is never re-run or undone.
func (a *app) finishCommitPush(seq int, ownerPath string, ownerToken int, timer schedulerTimer, err error) {
	if timer != nil {
		timer.Stop()
	}
	if seq != a.busySeq {
		return
	}
	a.busyCount.Set(0)
	a.busyVisible.Set(false)
	a.busyLabel.Set("")
	a.busyNetwork.Set(false)
	a.busyCanceling.Set(false)
	a.activeWrite = false
	a.writeOwnerPath = ""
	a.writeOwnerToken = 0
	if a.cancelNetwork != nil {
		a.cancelNetwork()
		a.cancelNetwork = nil
	}

	currentPath := repoTabKey(a.repoPath.Peek())
	belongsCurrent := currentPath == ownerPath
	if err != nil {
		kind, _ := gitErrorKind(err)
		if errors.Is(err, context.Canceled) {
			kind = ErrCanceled
		} else if errors.Is(err, context.DeadlineExceeded) {
			kind = ErrTimeout
		}
		switch {
		case kind == ErrCanceled:
			a.notifyInfo("已取消推送，提交已保留")
		case belongsCurrent:
			a.showErrorDialog("推送", err)
		default:
			a.notifyWarning("推送失败（" + filepath.Base(ownerPath) + "）：" + firstLine(err.Error()))
		}
	} else {
		a.notifySuccess("推送完成")
	}
	if belongsCurrent {
		a.scheduler.Immediate(a.repoGen.Peek())
	} else if ownerPath != "" {
		if tab, ok := a.tabs[ownerPath]; ok {
			tab.AfterWrite = true
		}
	}
}

// cancelActiveWrite asks the running network operation to stop. Only a
// network write has a cancel handle; the label turns into "正在取消…" once.
func (a *app) cancelActiveWrite() {
	if a.cancelNetwork == nil || a.busyCanceling.Peek() {
		return
	}
	a.busyCanceling.Set(true)
	a.busyLabel.Set("正在取消…")
	cancel := a.cancelNetwork
	cancel()
}

// --- actions used by the shell and the sidebar -----------------------------

func (a *app) refreshNow() {
	gen := a.repoGen.Peek()
	if gen == 0 || a.repoPath.Peek() == "" {
		return
	}
	a.scheduler.Immediate(gen)
}

func (a *app) doCheckoutBranch(m Meta, name string) {
	if m.Repo.Root == "" {
		return
	}
	rr := m.Repo
	a.runWrite("checkout", "检出中…", false, func() {
		a.notifySuccess("已切换分支 " + name)
	}, func(ctx context.Context) error {
		return a.svc.CheckoutBranch(ctx, rr, name)
	})
}

func (a *app) doCheckoutRemote(m Meta, name string) {
	if m.Repo.Root == "" {
		return
	}
	rr := m.Repo
	a.runWrite("checkout", "检出中…", false, func() {
		a.notifySuccess("已切换分支 " + name)
	}, func(ctx context.Context) error {
		return a.svc.CheckoutRemote(ctx, rr, name)
	})
}

// refVisibleInMeta reports whether a sidebar pick still names something in
// the snapshot. Workspace rows always count while a repository is loaded.
func refVisibleInMeta(m Meta, pick string) bool {
	if pick == "history" || pick == "working" || pick == "search" {
		return true
	}
	if strings.HasPrefix(pick, "st:") {
		for _, stash := range m.Stashes {
			if pick == "st:"+stash.Selector {
				return true
			}
		}
		return false
	}
	for _, ref := range m.Refs {
		switch ref.Kind {
		case RefLocalBranch:
			if pick == "b:"+ref.FullName {
				return true
			}
		case RefRemoteBranch:
			if pick == "r:"+ref.FullName {
				return true
			}
		case RefTag:
			if pick == "t:"+ref.FullName {
				return true
			}
		}
	}
	return false
}

// refForPick returns the ref a sidebar row shows history for.
func refForPick(m Meta, pick string) string {
	for _, ref := range m.Refs {
		var key string
		switch ref.Kind {
		case RefLocalBranch:
			key = "b:" + ref.FullName
		case RefRemoteBranch:
			key = "r:" + ref.FullName
		case RefTag:
			key = "t:" + ref.FullName
		}
		if key == pick {
			return ref.Name
		}
	}
	return ""
}

// applyMetaDefaults is the watch apply body: it never runs on a background
// goroutine. It picks the default view only when nothing is chosen, falls back
// to history when the chosen ref vanished, and records the ref it sees.
func (a *app) applyMetaDefaults(m Meta) {
	if m.Repo.Root == "" {
		return
	}
	pick := a.sidebarPick.Peek()
	if pick == "" {
		if len(m.Changes) > 0 {
			a.sidebarPick.Set("working")
		} else {
			a.sidebarPick.Set("history")
		}
		return
	}
	if !refVisibleInMeta(m, pick) {
		a.sidebarPick.Set("history")
		a.historyRef.Set("")
		a.historyAllBranches.Set(true)
		return
	}
	if strings.HasPrefix(pick, "b:") || strings.HasPrefix(pick, "r:") || strings.HasPrefix(pick, "t:") {
		if a.historyRef.Peek() == "" {
			if ref := refForPick(m, pick); ref != "" {
				a.historyRef.Set(ref)
				a.historyAllBranches.Set(false)
			}
		}
	}
	if pick == "history" && a.historyRef.Peek() != "" {
		a.historyRef.Set("")
		a.historyAllBranches.Set(true)
	}
}

// resolvedLogRef is the ref the history log source should ask for.
func (a *app) resolvedLogRef(m Meta) string {
	if !m.Branch.HasHead {
		return ""
	}
	if ref := a.historyRef.Peek(); ref != "" {
		return ref
	}
	if m.Branch.Detached || m.Branch.Name == "" {
		return "HEAD"
	}
	return m.Branch.Name
}

// setSidebarPick is the click handler shared by the shell and tests. Switching
// the history source clears the local history filter and selection and starts
// the log window at 400 again.
func (a *app) setSidebarPick(m Meta, row sidebarRow) {
	if row.Kind == sideWorkspace {
		switch row.Key {
		case "history":
			a.openHistoryWorkspace()
		case "working", "search":
			a.sidebarPick.Set(row.Key)
		}
		return
	}
	if row.Kind == sideStash {
		a.sidebarPick.Set(row.Key)
		a.historyRef.Set("")
		a.historyAllBranches.Set(true)
		a.logQuery.Set("")
		a.selectedCommit.Set("")
		a.selectedDetFile.Set("")
		a.logLimit.Set(400)
		return
	}
	oldRef := a.historyRef.Peek()
	newRef := row.Ref
	if oldRef != newRef || a.sidebarPick.Peek() != row.Key {
		a.logQuery.Set("")
		a.selectedCommit.Set("")
		a.selectedDetFile.Set("")
		a.logLimit.Set(400)
	}
	a.sidebarPick.Set(row.Key)
	a.historyRef.Set(newRef)
	a.historyAllBranches.Set(false)
}

// openHistoryWorkspace is the shared reset for WORKSPACE → History and Ctrl+2.
func (a *app) openHistoryWorkspace() {
	a.sidebarPick.Set("history")
	a.historyRef.Set("")
	a.historyAllBranches.Set(true)
	a.logQuery.Set("")
	a.selectedCommit.Set("")
	a.selectedDetFile.Set("")
	a.logLimit.Set(400)
}

// setHistoryScope is the handler for the range control. All/current clear any
// sidebar branch pick so a later meta refresh does not restore the old ref.
func (a *app) setHistoryScope(allBranches bool) {
	a.historyAllBranches.Set(allBranches)
	a.historyRef.Set("")
	a.sidebarPick.Set("history")
	a.selectedCommit.Set("")
	a.selectedDetFile.Set("")
	a.logLimit.Set(400)
}
