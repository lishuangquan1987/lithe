package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

type GitFlowKind string

const (
	GitFlowFeature GitFlowKind = "feature"
	GitFlowRelease GitFlowKind = "release"
	GitFlowHotfix  GitFlowKind = "hotfix"
)

// GitFlowConfig mirrors the six standard git-flow configuration keys. Its
// Initialized flag is derived from whether master and develop are configured.
type GitFlowConfig struct {
	Master, Develop                            string
	FeaturePrefix, ReleasePrefix, HotfixPrefix string
	VersionTagPrefix                           string
	Initialized                                bool
}

func gitFlowCleanConfig(c GitFlowConfig) GitFlowConfig {
	c.Master = strings.TrimSpace(c.Master)
	c.Develop = strings.TrimSpace(c.Develop)
	c.FeaturePrefix = strings.TrimSpace(c.FeaturePrefix)
	c.ReleasePrefix = strings.TrimSpace(c.ReleasePrefix)
	c.HotfixPrefix = strings.TrimSpace(c.HotfixPrefix)
	c.VersionTagPrefix = strings.TrimSpace(c.VersionTagPrefix)
	c.Initialized = c.Master != "" && c.Develop != ""
	return c
}

func gitFlowDefaultConfig(m Meta) GitFlowConfig {
	master := "master"
	branches := localBranchNames(m)
	if !slices.Contains(branches, "master") {
		if slices.Contains(branches, "main") {
			master = "main"
		} else if m.Branch.HasHead && m.Branch.Name != "" {
			master = m.Branch.Name
		}
	}
	return GitFlowConfig{
		Master: master, Develop: "develop",
		FeaturePrefix: "feature/", ReleasePrefix: "release/", HotfixPrefix: "hotfix/",
		VersionTagPrefix: "",
	}
}

func gitFlowConfigFromInputs(master, develop, feature, release, hotfix, versionTag string) GitFlowConfig {
	return gitFlowCleanConfig(GitFlowConfig{
		Master: master, Develop: develop,
		FeaturePrefix: feature, ReleasePrefix: release, HotfixPrefix: hotfix,
		VersionTagPrefix: versionTag,
	})
}

func gitFlowPrefixProblem(label, prefix string, required bool) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		if required {
			return "请输入 " + label + " 分支前缀"
		}
		return ""
	}
	if msg := branchNameError(prefix + "x"); msg != "" {
		return label + " 分支前缀无效：" + msg
	}
	return ""
}

func validateGitFlowConfig(cfg GitFlowConfig) string {
	cfg = gitFlowCleanConfig(cfg)
	if msg := branchNameError(cfg.Master); msg != "" {
		return "master 分支名称无效：" + msg
	}
	if msg := branchNameError(cfg.Develop); msg != "" {
		return "develop 分支名称无效：" + msg
	}
	if cfg.Master == cfg.Develop {
		return "master 与 develop 不能是同一分支"
	}
	for _, p := range []struct {
		label, value string
		required     bool
	}{
		{"feature", cfg.FeaturePrefix, true},
		{"release", cfg.ReleasePrefix, true},
		{"hotfix", cfg.HotfixPrefix, true},
		{"版本标签", cfg.VersionTagPrefix, false},
	} {
		if msg := gitFlowPrefixProblem(p.label, p.value, p.required); msg != "" {
			return msg
		}
	}
	return ""
}

func gitFlowValidKind(kind GitFlowKind) bool {
	return kind == GitFlowFeature || kind == GitFlowRelease || kind == GitFlowHotfix
}

func gitFlowKindLabel(kind GitFlowKind) string {
	switch kind {
	case GitFlowFeature:
		return "Feature"
	case GitFlowRelease:
		return "Release"
	case GitFlowHotfix:
		return "Hotfix"
	default:
		return string(kind)
	}
}

func gitFlowPrefix(kind GitFlowKind, cfg GitFlowConfig) string {
	switch kind {
	case GitFlowFeature:
		return cfg.FeaturePrefix
	case GitFlowRelease:
		return cfg.ReleasePrefix
	case GitFlowHotfix:
		return cfg.HotfixPrefix
	}
	return ""
}

func gitFlowBase(kind GitFlowKind, cfg GitFlowConfig) string {
	if kind == GitFlowFeature {
		return cfg.Develop
	}
	return cfg.Master
}

func gitFlowNewBranchName(cfg GitFlowConfig, kind GitFlowKind, suffix string) (string, string) {
	cfg = gitFlowCleanConfig(cfg)
	if !gitFlowValidKind(kind) {
		return "", "未知的 Git Flow 流程"
	}
	if msg := validateGitFlowConfig(cfg); msg != "" {
		return "", msg
	}
	suffix = strings.TrimSpace(suffix)
	if msg := branchNameError(suffix); msg != "" {
		return "", msg
	}
	full := gitFlowPrefix(kind, cfg) + suffix
	if msg := branchNameError(full); msg != "" {
		return "", msg
	}
	if full == cfg.Master || full == cfg.Develop {
		return "", "不能创建与基础分支同名的分支：" + full
	}
	return full, ""
}

func gitFlowFinishCandidates(cfg GitFlowConfig, kind GitFlowKind, m Meta) []string {
	if !gitFlowValidKind(kind) {
		return nil
	}
	prefix := gitFlowPrefix(kind, gitFlowCleanConfig(cfg))
	if prefix == "" {
		return nil
	}
	var out []string
	for _, branch := range localBranchNames(m) {
		if strings.HasPrefix(branch, prefix) && branch != prefix &&
			branch != cfg.Master && branch != cfg.Develop {
			out = append(out, branch)
		}
	}
	return out
}

func gitFlowFinishFallback(candidates []string, selected string) string {
	if slices.Contains(candidates, selected) {
		return selected
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return ""
}

// gitFlowFinishTag returns the tag created when completing a release or
// hotfix branch. Feature branches have no tag.
func gitFlowFinishTag(cfg GitFlowConfig, kind GitFlowKind, branch string) (string, string) {
	if kind == GitFlowFeature {
		return "", ""
	}
	prefix := gitFlowPrefix(kind, cfg)
	if prefix == "" || !strings.HasPrefix(branch, prefix) {
		return "", "所选分支不属于当前 " + gitFlowKindLabel(kind) + " 前缀"
	}
	suffix := strings.TrimPrefix(branch, prefix)
	if suffix == "" {
		return "", "分支名称缺少版本后缀"
	}
	tag := gitFlowCleanConfig(cfg).VersionTagPrefix + suffix
	if msg := branchNameError(tag); msg != "" {
		return "", "无法生成有效的版本标签：" + tag
	}
	return tag, ""
}

func gitFlowOpsReason(m Meta) string {
	if m.Ops.Merge || m.Ops.Rebase || m.Ops.CherryPick || m.Ops.Revert {
		return "请先完成或中止进行中的合并、变基、拣选或回退"
	}
	return ""
}

func gitFlowBranchExists(m Meta, branch string) bool {
	if branch == "" {
		return false
	}
	return slices.Contains(localBranchNames(m), branch)
}

func gitFlowTagExists(m Meta, tag string) bool {
	for _, r := range m.Refs {
		if r.Kind == RefTag && r.Name == tag {
			return true
		}
	}
	return false
}

func gitFlowInitReason(cfg GitFlowConfig, m Meta) string {
	if !m.Branch.HasHead {
		return "先完成首次提交"
	}
	if msg := gitFlowOpsReason(m); msg != "" {
		return msg
	}
	if msg := validateGitFlowConfig(cfg); msg != "" {
		return msg
	}
	if !gitFlowBranchExists(m, gitFlowCleanConfig(cfg).Master) {
		return "缺少 master 分支：" + gitFlowCleanConfig(cfg).Master
	}
	return ""
}

func gitFlowStartReason(cfg GitFlowConfig, m Meta, kind GitFlowKind, suffix string) string {
	if !m.Branch.HasHead {
		return "先完成首次提交"
	}
	if msg := gitFlowOpsReason(m); msg != "" {
		return msg
	}
	cfg = gitFlowCleanConfig(cfg)
	if !gitFlowValidKind(kind) {
		return "未知的 Git Flow 流程"
	}
	if msg := validateGitFlowConfig(cfg); msg != "" {
		return msg
	}
	if !gitFlowBranchExists(m, gitFlowBase(kind, cfg)) {
		return "缺少基础分支：" + gitFlowBase(kind, cfg)
	}
	if kind != GitFlowFeature && !gitFlowBranchExists(m, cfg.Develop) {
		return "缺少基础分支：" + cfg.Develop
	}
	full, msg := gitFlowNewBranchName(cfg, kind, suffix)
	if msg != "" {
		return msg
	}
	if gitFlowBranchExists(m, full) {
		return "分支已存在：" + full
	}
	return ""
}

func gitFlowFinishReason(cfg GitFlowConfig, m Meta, kind GitFlowKind, branch string) string {
	if !m.Branch.HasHead {
		return "先完成首次提交"
	}
	if msg := gitFlowOpsReason(m); msg != "" {
		return msg
	}
	cfg = gitFlowCleanConfig(cfg)
	if !gitFlowValidKind(kind) {
		return "未知的 Git Flow 流程"
	}
	if msg := validateGitFlowConfig(cfg); msg != "" {
		return msg
	}
	if kind == GitFlowFeature {
		if !gitFlowBranchExists(m, cfg.Develop) {
			return "缺少基础分支：" + cfg.Develop
		}
	} else if !gitFlowBranchExists(m, cfg.Master) || !gitFlowBranchExists(m, cfg.Develop) {
		if !gitFlowBranchExists(m, cfg.Master) {
			return "缺少基础分支：" + cfg.Master
		}
		return "缺少基础分支：" + cfg.Develop
	}
	candidates := gitFlowFinishCandidates(cfg, kind, m)
	if len(candidates) == 0 {
		return "没有可完成的 " + gitFlowKindLabel(kind) + " 分支"
	}
	if branch == "" {
		return "请选择要完成的分支"
	}
	if !slices.Contains(candidates, branch) {
		return "所选分支不属于当前 " + gitFlowKindLabel(kind) + " 前缀"
	}
	if kind != GitFlowFeature {
		tag, msg := gitFlowFinishTag(cfg, kind, branch)
		if msg != "" {
			return msg
		}
		if gitFlowTagExists(m, tag) {
			return "标签已存在：" + tag
		}
	}
	return ""
}

// --- service -----------------------------------------------------------------

func gitFlowGitError(op, msg string) error {
	return &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: msg}
}

func gitFlowHasRef(ctx context.Context, g *gitRunner, rr RepoInfo, op, ref string) (bool, error) {
	_, err := g.read(ctx, rr.Root, op, maxStructuredOut, "rev-parse", "--verify", "--quiet", ref)
	if err == nil {
		return true, nil
	}
	var ge *GitError
	if errors.As(err, &ge) && ge.ExitCode == 1 {
		return false, nil
	}
	return false, err
}

func gitFlowRequireBranch(ctx context.Context, g *gitRunner, rr RepoInfo, op, branch string) error {
	exists, err := gitFlowHasRef(ctx, g, rr, op, "refs/heads/"+branch)
	if err != nil {
		return err
	}
	if !exists {
		return gitFlowGitError(op, "缺少基础分支："+branch)
	}
	return nil
}

func (s *gitService) ReadGitFlowConfig(ctx context.Context, rr RepoInfo) (GitFlowConfig, error) {
	data, err := s.g.read(ctx, rr.Root, "gitflow-config", maxStructuredOut,
		"config", "--local", "--list", "-z")
	if err != nil {
		return GitFlowConfig{}, err
	}
	return parseGitFlowConfig(data), nil
}

func parseGitFlowConfig(data []byte) GitFlowConfig {
	cfg := GitFlowConfig{FeaturePrefix: "feature/", ReleasePrefix: "release/", HotfixPrefix: "hotfix/"}
	for _, record := range bytes.Split(data, []byte{0}) {
		if len(record) == 0 {
			continue
		}
		key, value, _ := strings.Cut(string(record), "\n")
		switch key {
		case "gitflow.branch.master":
			cfg.Master = value
		case "gitflow.branch.develop":
			cfg.Develop = value
		case "gitflow.prefix.feature":
			cfg.FeaturePrefix = value
		case "gitflow.prefix.release":
			cfg.ReleasePrefix = value
		case "gitflow.prefix.hotfix":
			cfg.HotfixPrefix = value
		case "gitflow.prefix.versiontag":
			cfg.VersionTagPrefix = value
		}
	}
	cfg.Initialized = cfg.Master != "" && cfg.Develop != ""
	return cfg
}

func gitFlowConfigValues(cfg GitFlowConfig) []string {
	return []string{
		"gitflow.branch.master", cfg.Master,
		"gitflow.branch.develop", cfg.Develop,
		"gitflow.prefix.feature", cfg.FeaturePrefix,
		"gitflow.prefix.release", cfg.ReleasePrefix,
		"gitflow.prefix.hotfix", cfg.HotfixPrefix,
		"gitflow.prefix.versiontag", cfg.VersionTagPrefix,
	}
}

func (s *gitService) InitGitFlow(ctx context.Context, rr RepoInfo, cfg GitFlowConfig) error {
	cfg = gitFlowCleanConfig(cfg)
	if msg := validateGitFlowConfig(cfg); msg != "" {
		return gitFlowGitError("gitflow-init", msg)
	}
	return s.writes.Do(ctx, "gitflow-init", func(ctx context.Context) error {
		exists, err := gitFlowHasRef(ctx, s.g, rr, "gitflow-init", "refs/heads/"+cfg.Master)
		if err != nil {
			return err
		}
		if !exists {
			return gitFlowGitError("gitflow-init", "master 分支不存在："+cfg.Master)
		}
		developExists, err := gitFlowHasRef(ctx, s.g, rr, "gitflow-init", "refs/heads/"+cfg.Develop)
		if err != nil {
			return err
		}
		if developExists {
			if err := s.g.localWrite(ctx, rr.Root, "gitflow-init", nil, "switch", cfg.Develop); err != nil {
				return err
			}
		} else {
			if err := s.g.localWrite(ctx, rr.Root, "gitflow-init", nil,
				"switch", "-c", cfg.Develop, cfg.Master); err != nil {
				return err
			}
		}
		values := gitFlowConfigValues(cfg)
		for i := 0; i < len(values); i += 2 {
			if err := s.g.localWrite(ctx, rr.Root, "gitflow-init", nil,
				"config", "--local", values[i], values[i+1]); err != nil {
				return err
			}
		}
		return nil
	})
}

func gitFlowKindPrefixCheck(cfg GitFlowConfig, kind GitFlowKind) (string, string) {
	cfg = gitFlowCleanConfig(cfg)
	if !gitFlowValidKind(kind) {
		return "", "未知的 Git Flow 流程"
	}
	if msg := validateGitFlowConfig(cfg); msg != "" {
		return "", msg
	}
	return gitFlowPrefix(kind, cfg), ""
}

func (s *gitService) StartGitFlow(ctx context.Context, rr RepoInfo, cfg GitFlowConfig, kind GitFlowKind, suffix string) error {
	cfg = gitFlowCleanConfig(cfg)
	full, msg := gitFlowNewBranchName(cfg, kind, suffix)
	if msg != "" {
		return gitFlowGitError("gitflow-start", msg)
	}
	return s.writes.Do(ctx, "gitflow-start", func(ctx context.Context) error {
		base := gitFlowBase(kind, cfg)
		if err := gitFlowRequireBranch(ctx, s.g, rr, "gitflow-start", base); err != nil {
			return err
		}
		if kind != GitFlowFeature {
			if err := gitFlowRequireBranch(ctx, s.g, rr, "gitflow-start", cfg.Develop); err != nil {
				return err
			}
		}
		exists, err := gitFlowHasRef(ctx, s.g, rr, "gitflow-start", "refs/heads/"+full)
		if err != nil {
			return err
		}
		if exists {
			return gitFlowGitError("gitflow-start", "分支已存在："+full)
		}
		return s.g.localWrite(ctx, rr.Root, "gitflow-start", nil, "switch", "-c", full, base)
	})
}

func (s *gitService) FinishGitFlow(ctx context.Context, rr RepoInfo, cfg GitFlowConfig, kind GitFlowKind, branch string) error {
	cfg = gitFlowCleanConfig(cfg)
	if prefix, msg := gitFlowKindPrefixCheck(cfg, kind); msg != "" {
		return gitFlowGitError("gitflow-finish", msg)
	} else if !strings.HasPrefix(branch, prefix) || branch == prefix {
		return gitFlowGitError("gitflow-finish", "所选分支不属于当前 "+gitFlowKindLabel(kind)+" 前缀")
	}
	var tag string
	if kind != GitFlowFeature {
		var msg string
		tag, msg = gitFlowFinishTag(cfg, kind, branch)
		if msg != "" {
			return gitFlowGitError("gitflow-finish", msg)
		}
	}
	return s.writes.Do(ctx, "gitflow-finish", func(ctx context.Context) error {
		exists, err := gitFlowHasRef(ctx, s.g, rr, "gitflow-finish", "refs/heads/"+branch)
		if err != nil {
			return err
		}
		if !exists {
			return gitFlowGitError("gitflow-finish", "本地分支不存在："+branch)
		}
		if err := gitFlowRequireBranch(ctx, s.g, rr, "gitflow-finish", cfg.Develop); err != nil {
			return err
		}
		if kind != GitFlowFeature {
			if err := gitFlowRequireBranch(ctx, s.g, rr, "gitflow-finish", cfg.Master); err != nil {
				return err
			}
		}
		if kind != GitFlowFeature {
			tagged, err := gitFlowHasRef(ctx, s.g, rr, "gitflow-finish", "refs/tags/"+tag)
			if err != nil {
				return err
			}
			if tagged {
				return gitFlowGitError("gitflow-finish", "标签已存在："+tag)
			}
		}
		write := func(args ...string) error {
			return s.g.localWrite(ctx, rr.Root, "gitflow-finish", nil, args...)
		}
		merge := func(branch string) error {
			err := write("merge", "--no-ff", "--no-edit", branch)
			if err == nil {
				return nil
			}
			var ge *GitError
			if errors.As(err, &ge) && ge.Kind == ErrGit {
				unmerged, readErr := s.g.read(ctx, rr.Root, "gitflow-conflict", 4096,
					"diff", "--name-only", "--diff-filter=U", "--")
				if readErr == nil {
					files := strings.TrimSpace(string(unmerged))
					if files != "" {
						ge.Kind = ErrConflict
						ge.Stderr = "CONFLICT: " + files
					}
				}
			}
			return err
		}
		if kind == GitFlowFeature {
			if err := write("switch", cfg.Develop); err != nil {
				return err
			}
			if err := merge(branch); err != nil {
				return err
			}
			return write("branch", "-d", branch)
		}
		if err := write("switch", cfg.Master); err != nil {
			return err
		}
		if err := merge(branch); err != nil {
			return err
		}
		if err := write("tag", tag); err != nil {
			return err
		}
		if err := write("switch", cfg.Develop); err != nil {
			return err
		}
		if err := merge(branch); err != nil {
			return err
		}
		return write("branch", "-d", branch)
	})
}

// --- dialog ------------------------------------------------------------------

type gitFlowDialogState struct {
	open *ui.Signal[bool]
	rev  *ui.Signal[int]
	kind *ui.Signal[string]

	master, develop                            *ui.Signal[string]
	featurePrefix, releasePrefix, hotfixPrefix *ui.Signal[string]
	versionTagPrefix                           *ui.Signal[string]
	suffix                                     *ui.Signal[string]
	finishBranch                               *ui.Signal[string]
	err                                        *ui.Signal[string]

	gen           int
	rr            RepoInfo
	meta          Meta
	cfg           GitFlowConfig
	loadedRev     int
	loadedRefresh int
	pending       *ui.Signal[bool]
	pendingOwner  int
	generation    int
}

func newGitFlowDialogState() *gitFlowDialogState {
	return &gitFlowDialogState{
		open:   ui.NewSignal(false),
		rev:    ui.NewSignal(0),
		kind:   ui.NewSignal(string(GitFlowFeature)),
		master: ui.NewSignal("master"), develop: ui.NewSignal("develop"),
		featurePrefix: ui.NewSignal("feature/"), releasePrefix: ui.NewSignal("release/"),
		hotfixPrefix: ui.NewSignal("hotfix/"), versionTagPrefix: ui.NewSignal(""),
		suffix: ui.NewSignal(""), finishBranch: ui.NewSignal(""), err: ui.NewSignal(""),
		pending: ui.NewSignal(false),
	}
}

func openGitFlowDialog(a *app, m Meta) {
	st := a.dialogs().gitFlow
	rr := m.Repo
	if rr.Root == "" {
		rr = a.repoInfo.Peek()
	}
	st.gen = a.repoGen.Peek()
	st.rr = rr
	st.meta = m
	seed := gitFlowDefaultConfig(m)
	st.master.Set(seed.Master)
	st.develop.Set(seed.Develop)
	st.featurePrefix.Set(seed.FeaturePrefix)
	st.releasePrefix.Set(seed.ReleasePrefix)
	st.hotfixPrefix.Set(seed.HotfixPrefix)
	st.versionTagPrefix.Set(seed.VersionTagPrefix)
	st.kind.Set(string(GitFlowFeature))
	st.suffix.Set("")
	st.finishBranch.Set("")
	st.err.Set("")
	st.loadedRev = 0
	st.loadedRefresh = 0
	st.generation++
	st.pendingOwner = 0
	st.pending.Set(false)
	st.rev.Set(st.rev.Peek() + 1)
	st.open.Set(true)
}

func (a *app) gitFlowConfigFromDialog(st *gitFlowDialogState) GitFlowConfig {
	return gitFlowConfigFromInputs(st.master.Get(), st.develop.Get(),
		st.featurePrefix.Get(), st.releasePrefix.Get(), st.hotfixPrefix.Get(),
		st.versionTagPrefix.Get())
}

func (a *app) gitFlowDialogMeta(st *gitFlowDialogState) Meta {
	return a.dialogs().gitFlowMeta(st)
}

func (a *app) submitGitFlowInit() {
	st := a.dialogs().gitFlow
	if a.busyCount.Peek() > 0 {
		st.open.Set(true)
		return
	}
	m := a.gitFlowDialogMeta(st)
	cfg := a.gitFlowConfigFromDialog(st)
	if reason := gitFlowInitReason(cfg, m); reason != "" {
		st.err.Set(reason)
		st.open.Set(true)
		return
	}
	st.err.Set("")
	st.open.Set(true)
	rr := st.rr
	a.runWriteResult("gitflow-init", "正在初始化 Git Flow…", false, func(err error, sameActivation bool) {
		if !sameActivation {
			a.notifyStaleWrite("gitflow-init", rr.Root, err)
			return
		}
		if err != nil {
			a.reportDialogOpError(st.open, st.err, "初始化 Git Flow", err)
			return
		}
		st.err.Set("")
		st.rev.Set(st.rev.Peek() + 1)
		a.notifySuccess("Git Flow 已初始化")
	}, func(ctx context.Context) error {
		return a.hooks.initGitFlow(ctx, a.svc, rr, cfg)
	})
}

func (a *app) submitGitFlowStart() {
	st := a.dialogs().gitFlow
	if a.busyCount.Peek() > 0 {
		st.open.Set(true)
		return
	}
	if st.loadedRev != st.rev.Peek() {
		return
	}
	m := a.gitFlowDialogMeta(st)
	cfg := st.cfg
	kind := GitFlowKind(st.kind.Peek())
	suffix := st.suffix.Peek()
	if reason := gitFlowStartReason(cfg, m, kind, suffix); reason != "" {
		st.err.Set(reason)
		st.open.Set(true)
		return
	}
	st.err.Set("")
	st.open.Set(true)
	rr := st.rr
	a.runWriteResult("gitflow-start", "正在创建 Git Flow 分支…", false, func(err error, sameActivation bool) {
		if !sameActivation {
			a.notifyStaleWrite("gitflow-start", rr.Root, err)
			return
		}
		if err != nil {
			a.reportDialogOpError(st.open, st.err, "创建 Git Flow 分支", err)
			return
		}
		st.err.Set("")
		st.suffix.Set("")
		if full, _ := gitFlowNewBranchName(cfg, kind, suffix); full != "" {
			st.finishBranch.Set(full)
		}
		st.rev.Set(st.rev.Peek() + 1)
		a.notifySuccess("已创建 " + gitFlowKindLabel(kind) + " 分支")
	}, func(ctx context.Context) error {
		return a.hooks.startGitFlow(ctx, a.svc, rr, cfg, kind, suffix)
	})
}

func (a *app) submitGitFlowFinish() {
	st := a.dialogs().gitFlow
	if a.busyCount.Peek() > 0 {
		st.open.Set(true)
		return
	}
	if st.loadedRev != st.rev.Peek() {
		return
	}
	m := a.gitFlowDialogMeta(st)
	cfg := st.cfg
	kind := GitFlowKind(st.kind.Peek())
	branch := st.finishBranch.Peek()
	if reason := gitFlowFinishReason(cfg, m, kind, branch); reason != "" {
		st.err.Set(reason)
		st.open.Set(true)
		return
	}
	st.err.Set("")
	st.open.Set(true)
	rr := st.rr
	a.runWriteResult("gitflow-finish", "正在完成 Git Flow 分支…", false, func(err error, sameActivation bool) {
		if !sameActivation {
			a.notifyStaleWrite("gitflow-finish", rr.Root, err)
			return
		}
		if err != nil {
			a.reportDialogOpError(st.open, st.err, "完成 Git Flow 分支", err)
			return
		}
		st.err.Set("")
		st.finishBranch.Set("")
		st.rev.Set(st.rev.Peek() + 1)
		a.notifySuccess("已完成 " + gitFlowKindLabel(kind) + " 分支 " + branch)
	}, func(ctx context.Context) error {
		return a.hooks.finishGitFlow(ctx, a.svc, rr, cfg, kind, branch)
	})
}

type gitFlowConfigKey struct {
	Gen, Rev, RefreshRev int
	Enabled              bool
	Repo                 RepoInfo
}

type gitFlowLoaded struct {
	Rev, RefreshRev int
	Config          GitFlowConfig
	Meta            Meta
}

func (a *app) newGitFlowConfigAsync(st *gitFlowDialogState) *ui.Async[gitFlowLoaded] {
	ctx := ui.Current()
	return ui.NewAsync(
		func() gitFlowConfigKey {
			return gitFlowConfigKey{Gen: st.gen, Rev: st.rev.Get(), RefreshRev: a.refreshRev.Get(),
				Enabled: st.open.Get() && st.rr.Root != "", Repo: st.rr}
		},
		func(fctx context.Context, key gitFlowConfigKey) (gitFlowLoaded, error) {
			gen, owner := st.generation, st.pendingOwner+1
			active := func() bool { return st.generation == gen && st.open.Peek() }
			ctx.Post(func() {
				if active() && st.pendingOwner < owner {
					st.pendingOwner = owner
					st.pending.Set(true)
				}
			})
			loaded, err := a.loadGitFlowConfig(fctx, key)
			ctx.Post(func() {
				if active() && st.pendingOwner <= owner {
					st.pendingOwner = 0
					st.pending.Set(false)
				}
			})
			return loaded, err
		},
	)
}

func (a *app) loadGitFlowConfig(ctx context.Context, key gitFlowConfigKey) (gitFlowLoaded, error) {
	if !key.Enabled || key.Repo.Root == "" {
		return gitFlowLoaded{Rev: key.Rev, RefreshRev: key.RefreshRev}, nil
	}
	cfg, err := a.hooks.loadGitFlowConfig(ctx, a.runner, key.Repo)
	if err != nil {
		return gitFlowLoaded{}, err
	}
	m, err := a.hooks.loadMeta(ctx, a.runner, key.Repo)
	if err != nil {
		return gitFlowLoaded{}, err
	}
	return gitFlowLoaded{Rev: key.Rev, RefreshRev: key.RefreshRev, Config: cfg, Meta: m}, nil
}

func (d *dialogController) gitFlowMeta(st *gitFlowDialogState) Meta {
	return st.meta
}

func (a *app) mountGitFlowDialog() {
	st := a.dialogs().gitFlow
	d := a.dialogs()
	config := a.newGitFlowConfigAsync(st)
	ui.Watch(func() bool { return st.pending.Get() }, func(now, _ bool) {
		if now {
			ui.Current().AddToast(ui.Toast{ID: "gitflow-refresh", Title: "正在刷新 Git Flow 配置…", Timeout: -1})
		} else {
			ui.Current().CloseToast("gitflow-refresh")
		}
	})
	t := ui.Untrack(ui.Current().Theme)
	errorView := func(err error, reset func()) {
		ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			ui.Text("读取 Git Flow 配置失败").Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(t.Text))
			ui.Text(readableError(err)).Style(s.FontSize(12), s.TextColor(t.TextMuted))
			ant.Button("重试", ant.Primary(), ant.OnClick(func() {
				if reset != nil {
					reset()
				}
			}))
		})
	}
	type selectionState struct{ Key, Selected, Next string }
	type loadedStamp struct{ Rev, RefreshRev int }
	a.dialogBase(st.open, "Git Flow", 680, func() {
		ui.Errored(errorView, func() {
			ui.Loading(func() {
				ant.Skeleton(ant.SkeletonRows(6), ant.SkeletonTitle(false))
			}, func() {
				ui.Watch(func() selectionState {
					if !st.open.Get() {
						return selectionState{}
					}
					loaded := config.Get()
					if loaded.Rev != st.rev.Peek() || !loaded.Config.Initialized {
						return selectionState{}
					}
					m := d.gitFlowMeta(st)
					kind := GitFlowKind(st.kind.Get())
					candidates := gitFlowFinishCandidates(loaded.Config, kind, m)
					selected := st.finishBranch.Get()
					return selectionState{Key: string(kind) + "\x00" + strings.Join(candidates, "\x00"),
						Selected: selected, Next: gitFlowFinishFallback(candidates, selected)}
				}, func(cur, _ selectionState) {
					if cur.Next != cur.Selected {
						st.finishBranch.Set(cur.Next)
					}
				})
				ui.Watch(func() loadedStamp {
					loaded := config.Get()
					return loadedStamp{Rev: loaded.Rev, RefreshRev: loaded.RefreshRev}
				}, func(cur, _ loadedStamp) {
					loaded := config.Get()
					if cur.Rev == st.rev.Peek() &&
						(cur.Rev != st.loadedRev || cur.RefreshRev != st.loadedRefresh) {
						st.cfg = loaded.Config
						st.meta = loaded.Meta
						st.loadedRev = cur.Rev
						st.loadedRefresh = cur.RefreshRev
					}
				})
				ui.Dynamic(func() {
					loaded := config.Get()
					if loaded.Rev != st.rev.Peek() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ant.Spinner()
							ui.Text("正在读取 Git Flow 配置…").Style(s.FontSize(12), s.TextColor(t.TextMuted))
						})
						return
					}
					m := d.gitFlowMeta(st)
					if !loaded.Config.Initialized {
						a.gitFlowInitForm(st, m)
						return
					}
					a.gitFlowFlows(st, m, loaded.Config)
				})
			})
		})
	}, modalAction{label: "关闭", autoFocus: true, onClick: func() {
		st.generation++
		st.pendingOwner = 0
		st.open.Set(false)
		st.pending.Set(false)
	}})
}

func (a *app) gitFlowInitForm(st *gitFlowDialogState, m Meta) {
	t := ui.Untrack(ui.Current().Theme)
	cfgForReason := func() GitFlowConfig { return a.gitFlowConfigFromDialog(st) }
	reason := func() string { return gitFlowInitReason(cfgForReason(), m) }
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Text("当前仓库还没有 Git Flow 配置。请确认 master / develop 标识与分支前缀；初始化将创建 develop（如缺失）并切换到 develop。").
			Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
		ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			master := ui.TextInput(st.master)
			master.Label("master 分支")
			master.Style(s.Width(170))
			dev := ui.TextInput(st.develop)
			dev.Label("develop 分支")
			dev.Style(s.Width(170))
			tag := ui.TextInput(st.versionTagPrefix)
			tag.Label("版本标签前缀")
			tag.Style(s.Width(170))
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			feature := ui.TextInput(st.featurePrefix)
			feature.Label("feature 分支前缀")
			feature.Style(s.Width(170))
			release := ui.TextInput(st.releasePrefix)
			release.Label("release 分支前缀")
			release.Style(s.Width(170))
			hotfix := ui.TextInput(st.hotfixPrefix)
			hotfix.Label("hotfix 分支前缀")
			hotfix.Style(s.Width(170))
		})
		ui.Show(func() bool { return reason() != "" }, func() {
			ui.Text(reason).Style(s.FontSize(12), s.TextColor(t.Danger), s.Width(s.Fill))
		})
		ui.Show(func() bool { return st.err.Get() != "" }, func() {
			ui.Text(st.err).Style(s.FontSize(12), s.TextColor(t.Danger), s.Width(s.Fill))
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			start := ant.Button("初始化 Git Flow", ant.Primary(), ant.OnClick(func() { a.submitGitFlowInit() }))
			start.Disabled(func() bool { return a.busyCount.Get() > 0 || reason() != "" })
		})
	})
}

func (a *app) gitFlowFlows(st *gitFlowDialogState, m Meta, cfg GitFlowConfig) {
	t := ui.Untrack(ui.Current().Theme)
	kind := func() GitFlowKind { return GitFlowKind(st.kind.Get()) }
	startReason := func() string {
		return gitFlowStartReason(cfg, m, kind(), st.suffix.Get())
	}
	finishReason := func() string {
		return gitFlowFinishReason(cfg, m, kind(), st.finishBranch.Get())
	}
	candidates := func() []string {
		return gitFlowFinishCandidates(cfg, kind(), m)
	}
	previewStart := func() string {
		full, msg := gitFlowNewBranchName(cfg, kind(), st.suffix.Get())
		if msg != "" {
			return ""
		}
		return "将创建分支 " + full + "（基于 " + gitFlowBase(kind(), cfg) + "）"
	}
	previewFinish := func() string {
		k := kind()
		if k == GitFlowFeature {
			return "将切换 develop、合并所选 Feature 分支并删除该分支。"
		}
		tag, msg := gitFlowFinishTag(cfg, k, st.finishBranch.Get())
		if msg != "" {
			return ""
		}
		return "将合并到 " + cfg.Master + " 并创建标签 " + tag + "，随后合并回 " + cfg.Develop + " 并删除分支。"
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("Git Flow 已初始化").Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(t.Text))
		})
		ui.Text(fmt.Sprintf("master：%s  ·  develop：%s  ·  feature：%s  ·  release：%s  ·  hotfix：%s  ·  标签前缀：%s",
			cfg.Master, cfg.Develop, cfg.FeaturePrefix, cfg.ReleasePrefix, cfg.HotfixPrefix, cfg.VersionTagPrefixOrDash())).
			Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
		ant.RadioGroup(func() {
			ant.Radio(st.kind, string(GitFlowFeature), "Feature 功能")
			ant.Radio(st.kind, string(GitFlowRelease), "Release 发布")
			ant.Radio(st.kind, string(GitFlowHotfix), "Hotfix 修复")
		})
		ui.Show(func() bool { return st.err.Get() != "" }, func() {
			ui.Text(st.err).Style(s.FontSize(12), s.TextColor(t.Danger), s.Width(s.Fill))
		})
		ui.Text("开始分支").Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(t.Text))
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.End)).Children(func() {
			input := ui.TextInput(st.suffix)
			input.Label("分支名称后缀")
			input.Placeholder(gitFlowPrefix(kind(), cfg) + "…")
			input.Style(s.Width(300))
			input.OnSubmit(func() { a.submitGitFlowStart() })
			btn := ant.Button("开始分支", ant.Primary(), ant.OnClick(func() { a.submitGitFlowStart() }))
			btn.Disabled(func() bool { return a.busyCount.Get() > 0 || startReason() != "" })
		})
		ui.Text(previewStart).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
		ui.Show(func() bool { return startReason() != "" }, func() {
			ui.Text(startReason).Style(s.FontSize(12), s.TextColor(t.Danger), s.Width(s.Fill))
		})

		ui.Text("完成分支").Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(t.Text))
		ui.Show(func() bool { return len(candidates()) > 0 }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.End)).Children(func() {
				sel := ant.Select(st.finishBranch, slices.Clone(candidates()),
					ant.AriaLabel("要完成的 "+gitFlowKindLabel(kind())+" 分支"))
				sel.Style(s.Width(300))
				btn := ant.Button("完成分支", ant.Danger(), ant.OnClick(func() { a.submitGitFlowFinish() }))
				btn.Disabled(func() bool { return a.busyCount.Get() > 0 || finishReason() != "" })
			})
		})
		ui.Text(previewFinish).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
		ui.Show(func() bool { return finishReason() != "" }, func() {
			ui.Text(finishReason).Style(s.FontSize(12), s.TextColor(t.Danger), s.Width(s.Fill))
		})
	})
}

func (c GitFlowConfig) VersionTagPrefixOrDash() string {
	if c.VersionTagPrefix == "" {
		return "（无）"
	}
	return c.VersionTagPrefix
}
