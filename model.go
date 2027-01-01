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
	Repo       RepoInfo
	Branch     BranchInfo
	Refs       []Ref
	Remotes    []string
	Stashes    []Stash
	Submodules []Submodule
	Changes    []Change
	Ops        OpsState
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

type SubmoduleState uint8

const (
	SubmoduleClean SubmoduleState = iota
	SubmoduleMismatch
	SubmoduleUninitialized
	SubmoduleConflict
)

type Submodule struct {
	Path   string
	Commit string // full hex OID from git; an all-zero OID in conflict state is a placeholder, not a real commit
	State  SubmoduleState
}

type SubmoduleUpdateRequest struct {
	Repo RepoInfo
	Path string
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

type StashDetail struct {
	Stash Stash
	Files []FileChange
	Base  string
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
	// Paths is a search-only index of changed paths, filled by the Search
	// view for already-loaded History rows. Regular log reads leave it nil.
	Paths []string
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
	// Uncommitted marks the synthetic "未提交的更改" row History puts above
	// the log. It has no commit behind it and no decorations.
	Uncommitted bool
}

type LogModel struct {
	RepoGen  int
	Ref      string
	Query    HistoryQuery
	Limit    int
	Commits  []CommitRow
	HasMore  bool
	MaxLanes int
}

// SignatureStatus is Git's %G? classification for a commit signature.
type SignatureStatus uint8

const (
	SignatureNone        SignatureStatus = iota // N: no signature
	SignatureGood                               // G: good signature
	SignatureBad                                // B: bad signature
	SignatureUntrusted                          // U: good signature with unknown validity
	SignatureCheckFailed                        // E: signature cannot be checked
	SignatureExpired                            // X: good signature expired
	SignatureKeyExpired                         // Y: good signature made by an expired key
	SignatureRevoked                            // R: good signature made by a revoked key
	SignatureUnknown                            // any other %G? code
	SignatureUnverified                         // signed object, but Git returned N
)

type CommitSignature struct {
	Status      SignatureStatus
	Signer      string // %GS
	Fingerprint string // %GF
}

type CommitDetail struct {
	Hash      string
	Files     []FileChange
	IsMerge   bool
	Signature CommitSignature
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
	LFSPointer   bool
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
	// Timeout is the deadline that expired for an ErrTimeout. Zero lets the
	// message fall back to the ordinary network timeout for legacy errors.
	Timeout time.Duration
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

type AuthorIdentity struct {
	Name, Email string
}

type HistoryScope uint8

const (
	HistoryAllBranches HistoryScope = iota
	HistoryCurrentBranch
	HistoryRef
)

type HistoryOrder uint8

const (
	HistoryDateOrder HistoryOrder = iota
	HistoryAncestorOrder
)

type HistoryQuery struct {
	Scope      HistoryScope
	Ref        string
	ShowRemote bool
	Order      HistoryOrder
	Author     string
}

type DiffHunkLine struct {
	Kind byte // ' ', '+', '-', or '\\'
	Text string
}

type DiffHunk struct {
	Header      string // "@@ -a,b +c,d @@ ..."
	Lines       []DiffHunkLine
	Patch       string // Header and Lines verbatim, for git apply stdin
	Fingerprint string // binds the whole patch digest and this hunk's Patch
}

type DiffPatch struct {
	Header          string
	Hunks           []DiffHunk
	Digest          string // SHA-256 of the raw unified diff the hunks came from
	UnsupportedNote string // binary / untracked / too large; empty when actionable
}

type FetchOptions struct {
	AllRemotes bool
	Prune      bool
	Tags       bool
}

type PullRequest struct {
	Remote, RemoteBranch, LocalBranch string
	CommitMerge, IncludeMessages      bool
	NoFastForward, Rebase             bool
}

type PushBranchPlan struct {
	Local, RemoteBranch string
	Track, Force        bool
}

type PushRequest struct {
	Remote   string
	Branches []PushBranchPlan
	AllTags  bool
}

type MergeOptions struct {
	NoCommit, IncludeMessages, NoFastForward, Rebase bool
	RenameThreshold                                  int // 0 omitted; 1-100 maps to -X find-renames=<n>%
}

type StashOptions struct {
	Message                                           string
	Paths                                             []string
	StagedOnly, KeepIndex, IncludeUntracked, AllStash bool
}

type TagOptions struct {
	Name, Target, Message, PushRemote string
	Lightweight, ForceMove            bool
}

type HunkAction uint8

const (
	HunkStage HunkAction = iota
	HunkUnstage
	HunkDiscard
)

type SearchField uint8

const (
	SearchMessage SearchField = iota
	SearchAuthor
	SearchHash
	SearchPath
)

type SearchQuery struct {
	Field      SearchField
	Text       string
	AllHistory bool
}

type SearchResult struct {
	RepoGen int
	Query   SearchQuery
	Commits []Commit
	HasMore bool
}
