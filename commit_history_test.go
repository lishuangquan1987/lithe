package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestRecentCommitMessagesLoadedIntoNewApp(t *testing.T) {
	cfg := appTestConfig()
	cfg.RecentCommitMessages = []string{"feat: kept", "fix: older"}
	a, _, _ := newAppTestEnv(t, cfg)
	if got := a.recentCommitMessages.Peek(); !slices.Equal(got, cfg.RecentCommitMessages) {
		t.Fatalf("recent commit messages = %#v, want %#v", got, cfg.RecentCommitMessages)
	}
}

func openCommitOptionsMenu(t *testing.T, tt *ui.Tester) {
	t.Helper()
	for attempt := 0; attempt < 20; attempt++ {
		if _, open := tt.AccessByRole(ui.RoleMenuItem, "修改最后一次提交"); open {
			return
		}
		if err := tt.Click("提交选项…"); err == nil {
			for i := 0; i < 4; i++ {
				tt.Frame()
			}
			if _, open := tt.AccessByRole(ui.RoleMenuItem, "修改最后一次提交"); open {
				return
			}
		}
		tt.Frame()
	}
	t.Fatalf("commit options did not stay open: %q", tt.Texts())
}

func closeCommitOptionsMenu(t *testing.T, tt *ui.Tester) {
	t.Helper()
	for attempt := 0; attempt < 20; attempt++ {
		if _, open := tt.AccessByRole(ui.RoleMenuItem, "修改最后一次提交"); !open {
			return
		}
		if err := tt.Click("提交选项…"); err == nil {
			for i := 0; i < 4; i++ {
				tt.Frame()
			}
		} else {
			tt.Frame()
		}
	}
	t.Fatalf("commit options did not close: %q", tt.Texts())
}

func TestCommitRecordsRecentMessageAndReusesItFromOptions(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	oldCommit := workcopyCommit
	t.Cleanup(func() { workcopyCommit = oldCommit })
	workcopyCommit = func(context.Context, *app, RepoInfo, string, bool) error {
		return nil
	}
	var saved []Config
	f.a.persist = func(cfg Config) { saved = append(saved, cfg) }

	const first = "feat: remember\n\nbody"
	f.a.commitMessage.Set(first)
	f.tt.Frame()
	if err := f.tt.Click("提交"); err != nil {
		t.Fatalf("click commit: %v", err)
	}
	waitTesterUntil(t, f.tt, "first recent message recorded", func() bool {
		return f.a.commitMessage.Peek() == "" &&
			slices.Equal(f.a.recentCommitMessages.Peek(), []string{first})
	})
	if !slices.Equal(f.a.cfg.RecentCommitMessages, []string{first}) {
		t.Fatalf("saved recent messages = %#v", f.a.cfg.RecentCommitMessages)
	}
	persisted := false
	for _, cfg := range saved {
		if slices.Equal(cfg.RecentCommitMessages, []string{first}) {
			persisted = true
			break
		}
	}
	if !persisted {
		t.Fatalf("persist never received recent messages: %#v", saved)
	}
	for i := 0; i < 10; i++ {
		f.tt.Frame()
	}

	label := commitMessageMenuLabel(first)
	openCommitOptionsMenu(t, f.tt)
	waitTesterUntil(t, f.tt, "recent commit option", func() bool {
		_, ok := f.tt.AccessByRole(ui.RoleMenuItem, label)
		return ok
	})
	if err := f.tt.Click(label); err != nil {
		t.Fatalf("choose recent commit option: %v", err)
	}
	waitTesterUntil(t, f.tt, "recent message fills draft", func() bool {
		return f.a.commitMessage.Peek() == first
	})

	const second = "fix: second\n\nmore"
	f.a.commitMessage.Set(second)
	f.tt.Frame()
	if err := f.tt.Click("提交"); err != nil {
		t.Fatalf("click second commit: %v", err)
	}
	waitTesterUntil(t, f.tt, "second recent message recorded", func() bool {
		return f.a.commitMessage.Peek() == "" &&
			slices.Equal(f.a.recentCommitMessages.Peek(), []string{second, first})
	})
	for i := 0; i < 10; i++ {
		f.tt.Frame()
	}
	openCommitOptionsMenu(t, f.tt)
	waitTesterUntil(t, f.tt, "both recent commit options", func() bool {
		_, firstOK := f.tt.AccessByRole(ui.RoleMenuItem, commitMessageMenuLabel(first))
		_, secondOK := f.tt.AccessByRole(ui.RoleMenuItem, commitMessageMenuLabel(second))
		return firstOK && secondOK
	})
	const draft = "draft keep"
	f.a.commitMessage.Set(draft)
	f.tt.Frame()
	if err := f.tt.Click("清除最近提交信息"); err != nil {
		t.Fatalf("clear recent commit messages: %v", err)
	}
	waitTesterUntil(t, f.tt, "recent messages cleared", func() bool {
		return len(f.a.recentCommitMessages.Peek()) == 0
	})
	for i := 0; i < 10; i++ {
		f.tt.Frame()
	}
	if f.a.commitMessage.Peek() != draft {
		t.Fatalf("clearing recent history changed draft: %q", f.a.commitMessage.Peek())
	}
	if len(f.a.cfg.RecentCommitMessages) != 0 {
		t.Fatalf("cleared config history = %#v", f.a.cfg.RecentCommitMessages)
	}
	openCommitOptionsMenu(t, f.tt)
	waitTesterUntil(t, f.tt, "cleared history removed from reopened options", func() bool {
		_, open := f.tt.AccessByRole(ui.RoleMenuItem, "修改最后一次提交")
		_, oldFirst := f.tt.AccessByRole(ui.RoleMenuItem, commitMessageMenuLabel(first))
		_, oldClear := f.tt.AccessByRole(ui.RoleMenuItem, "清除最近提交信息")
		return open && !oldFirst && !oldClear
	})
	// Close the reopened menu, record while no busy change happens, then open
	// again: the rebuilt menu must include the new entry.
	closeCommitOptionsMenu(t, f.tt)
	const idle = "feat: recorded while idle"
	f.a.recordCommitMessage(idle)
	for i := 0; i < 10; i++ {
		f.tt.Frame()
	}
	openCommitOptionsMenu(t, f.tt)
	waitTesterUntil(t, f.tt, "idle record appears in a reopened menu", func() bool {
		_, ok := f.tt.AccessByRole(ui.RoleMenuItem, commitMessageMenuLabel(idle))
		return ok
	})
}

func TestCommitFailureDoesNotRecordRecentMessage(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	oldCommit := workcopyCommit
	t.Cleanup(func() { workcopyCommit = oldCommit })
	workcopyCommit = func(context.Context, *app, RepoInfo, string, bool) error {
		return errors.New("simulated commit failure")
	}
	var saved []Config
	f.a.persist = func(cfg Config) { saved = append(saved, cfg) }
	const message = "feat: not saved"
	f.a.commitMessage.Set(message)
	f.tt.Frame()
	if err := f.tt.Click("提交"); err != nil {
		t.Fatalf("click failed commit: %v", err)
	}
	waitTesterUntil(t, f.tt, "commit failure dialog", func() bool {
		return f.a.errorDialogOpen.Peek()
	})
	if f.a.commitMessage.Peek() != message {
		t.Fatalf("failed commit changed draft: %q", f.a.commitMessage.Peek())
	}
	if len(f.a.recentCommitMessages.Peek()) != 0 || len(f.a.cfg.RecentCommitMessages) != 0 || len(saved) != 0 {
		t.Fatalf("failed commit recorded recent history: signal=%#v cfg=%#v saved=%#v",
			f.a.recentCommitMessages.Peek(), f.a.cfg.RecentCommitMessages, saved)
	}
}

func TestCommitThenPushRecordsBeforePushFails(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	oldCommit, oldPush := workcopyCommit, pushAfterCommit
	t.Cleanup(func() { workcopyCommit, pushAfterCommit = oldCommit, oldPush })
	workcopyCommit = func(context.Context, *app, RepoInfo, string, bool) error {
		return nil
	}
	pushAfterCommit = func(context.Context, *app, RepoInfo, PushRequest) error {
		return errors.New("simulated push failure")
	}
	const message = "feat: survive a push failure"
	f.a.pushImmediately.Set(true)
	f.a.commitMessage.Set(message)
	f.tt.Frame()
	if err := f.tt.Click("提交"); err != nil {
		t.Fatalf("click commit then push: %v", err)
	}
	waitTesterUntil(t, f.tt, "commit recorded despite push failure", func() bool {
		return f.a.busyCount.Peek() == 0 && f.a.errorDialogOpen.Peek() &&
			slices.Equal(f.a.recentCommitMessages.Peek(), []string{message})
	})
	if f.a.commitMessage.Peek() != "" {
		t.Fatalf("successful commit draft not cleared: %q", f.a.commitMessage.Peek())
	}
	if !slices.Equal(f.a.cfg.RecentCommitMessages, []string{message}) {
		t.Fatalf("config history after failed push = %#v", f.a.cfg.RecentCommitMessages)
	}
}
