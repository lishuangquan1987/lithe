package main

import (
	"fmt"
	"time"
)

// RepoInfo describes a verified Git work tree. GitDir belongs to the current
// worktree; CommonDir is shared with the main repository and linked worktrees.
type RepoInfo struct {
	Root      string
	GitDir    string
	CommonDir string
	Name      string
}

type Meta struct {
	Repo    RepoInfo
	Branch  BranchInfo
	Refs    []Ref
	Remotes []string
	Stashes []Stash
	Changes []Change
	Ops     OpsState
}

type BranchInfo struct {
	Name     string
	ShortOID string
	Detached bool
	OID      string
	HasHead  bool
	Upstream string
	Ahead    int
	Behind   int
}

type OpsState struct {
	Merge      bool
	Rebase     bool
	CherryPick bool
	Revert     bool
}

type ChangeGroup uint8

const (
	GroupUnstaged ChangeGroup = iota
	GroupStaged
)

type ChangeStatus byte

type Change struct {
	Group    ChangeGroup
	Status   ChangeStatus
	Path     string
	OrigPath string
	X, Y     byte
	Conflict bool
	Key      string
}

type RefKind uint8

const (
	RefLocalBranch RefKind = iota
	RefRemoteBranch
	RefTag
)

type Ref struct {
	Kind          RefKind
	Name          string
	FullName      string
	ShortOID      string
	Upstream      string
	Ahead, Behind int
	Current       bool
	CommitterDate time.Time
}

type Stash struct {
	Index    int
	Selector string
	Hash     string
	Message  string
	Time     time.Time
}

type DecorationKind uint8

const (
	DecHead DecorationKind = iota
	DecLocalBranch
	DecRemoteBranch
	DecTag
	DecOther
)

type Decoration struct {
	Kind    DecorationKind
	Name    string
	Target  string
	Current bool
}

type Commit struct {
	Hash           string
	ShortHash      string
	Parents        []string
	AuthorName     string
	AuthorEmail    string
	AuthorTime     time.Time
	CommitterName  string
	CommitterEmail string
	CommitTime     time.Time
	Subject        string
	Body           string
	Decorations    []Decoration
}

type LaneSlot struct {
	Hash  string
	Color uint8
}

type GraphEdgeKind uint8

const (
	EdgeNodeIn GraphEdgeKind = iota
	EdgeNodeOut
)

type GraphEdge struct {
	FromCol int
	ToCol   int
	Kind    GraphEdgeKind
}

type CommitRow struct {
	Commit
	Lane     int
	In       []LaneSlot
	Out      []LaneSlot
	Edges    []GraphEdge
	IsMerge  bool
	Overflow bool
}

type LogModel struct {
	RepoGen  int
	Ref      string
	Limit    int
	Commits  []CommitRow
	HasMore  bool
	MaxLanes int
}

type CommitDetail struct {
	Hash    string
	Files   []FileChange
	IsMerge bool
}

type FileChange struct {
	Status   ChangeStatus
	Path     string
	OrigPath string
}

type DiffSource uint8

const (
	DiffUnstaged DiffSource = iota
	DiffStaged
	DiffCommit
)

type DiffKind uint8

const (
	DiffText DiffKind = iota
	DiffBinary
	DiffTooLarge
	DiffSpecial
	DiffMissing
)

type FileDiff struct {
	Key          string
	Kind         DiffKind
	Old, New     string
	OldTruncated bool
	NewTruncated bool
	SizeOld      int64
	SizeNew      int64
	Note         string
}

type ErrorKind uint8

const (
	ErrGit ErrorKind = iota
	ErrGitMissing
	ErrGitOld
	ErrNotRepo
	ErrUnsafeRepo
	ErrLocked
	ErrConflict
	ErrAuth
	ErrNetwork
	ErrNonFastForward
	ErrDirtyOverwrite
	ErrNothingToDo
	ErrTimeout
	ErrCanceled
	ErrBranchUnmerged
)

type GitError struct {
	Kind     ErrorKind
	Op       string
	Args     []string
	ExitCode int
	Stderr   string
	LockPath string
	Version  string
}

func (e *GitError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Stderr != "" {
		return fmt.Sprintf("git %s failed: %s", e.Op, e.Stderr)
	}
	return fmt.Sprintf("git %s failed (exit %d)", e.Op, e.ExitCode)
}
