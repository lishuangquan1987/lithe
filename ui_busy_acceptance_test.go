package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestShellBusyAreaThresholdCancelAndViewSwitch(t *testing.T) {
	meta := shellTestMeta()
	for i := 0; i < 80; i++ {
		name := fmt.Sprintf("file-%04d.txt", i)
		meta.Changes = append(meta.Changes, Change{
			Group: GroupUnstaged, Status: 'M', Path: "bulk/" + name, Key: "u\x00bulk/" + name,
		})
	}
	a, clock := newShellFixture(t, meta)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "shell loaded", func() bool { return a.sidebarPick.Peek() == "working" })
	waitTesterUntil(t, tt, "bulk file list loaded", func() bool { return tt.HasText("file-0000.txt") })

	started := make(chan struct{})
	cancellationSeen := make(chan struct{})
	allowCancelReturn := make(chan struct{})
	a.runWrite("fetch", "获取中…", true, nil, func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		close(cancellationSeen)
		<-allowCancelReturn
		return ctx.Err()
	})
	<-started
	tt.Frame()
	if a.busyCount.Peek() != 1 {
		t.Fatalf("busyCount=%d after one frame, want immediate feedback", a.busyCount.Peek())
	}
	if b := shellButton(t, tt, "获取"); !b.Disabled {
		t.Fatalf("fetch stayed enabled while busy: %+v", b)
	}
	if tt.HasText("获取中…") {
		t.Fatal("busy task label appeared before the 150 ms threshold")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "取消"); ok {
		t.Fatal("network cancel appeared before the busy area did")
	}

	clock.Advance(149 * time.Millisecond)
	tt.Frame()
	if a.busyVisible.Peek() || tt.HasText("获取中…") {
		t.Fatal("busy area appeared at 149 ms")
	}
	clock.Advance(time.Millisecond)
	tt.Frame()
	if !a.busyVisible.Peek() || !tt.HasText("获取中…") {
		t.Fatalf("busy area missing at 150 ms: visible=%v texts=%q", a.busyVisible.Peek(), tt.Texts())
	}
	cancel, ok := tt.AccessByRole(ui.RoleButton, "取消")
	if !ok || cancel.Disabled {
		t.Fatalf("network cancel button at 150 ms: ok=%v info=%+v", ok, cancel)
	}
	if a.errorDialogOpen.Peek() {
		t.Fatal("blocking error dialog present while network fetch is busy")
	}
	if _, ok := tt.AccessByRole(ui.RoleDialog, ""); ok {
		t.Fatal("blocking dialog role present while network fetch is busy")
	}
	rect, ok := tt.Find("file-0000.txt")
	if !ok {
		t.Fatalf("first bulk file not visible while busy: %q", tt.Texts())
	}
	tt.Scroll(ui.Point{X: rect.X + 20, Y: rect.Y + rect.H/2}, 0, 3000)
	tt.Frame()
	if after, ok := tt.Find("file-0000.txt"); ok && after.Y >= rect.Y-1 {
		t.Fatalf("workcopy list did not scroll while network fetch busy: before=%+v after=%+v", rect, after)
	}
	revealed := ""
	for i := 1; i < 80; i++ {
		name := fmt.Sprintf("file-%04d.txt", i)
		r, ok := tt.Find(name)
		if ok && r.Y >= rect.Y+rect.H && r.Y < 650 {
			revealed = name
			break
		}
	}
	if revealed == "" {
		t.Fatalf("scrolling while busy revealed no subsequent file: %q", tt.Texts())
	}
	if a.busyCount.Peek() != 1 {
		t.Fatalf("busyCount=%d after scrolling, want network fetch still busy", a.busyCount.Peek())
	}
	if err := tt.Focus("提交信息"); err != nil {
		t.Fatalf("focus commit message while busy: %v", err)
	}
	tt.Type("draft")
	tt.Frame()
	if got := a.commitMessage.Peek(); got != "draft" {
		t.Fatalf("commit message input while busy = %q, want draft", got)
	}

	tt.Key(ui.Cmd, ui.Key2)
	tt.Frame()
	if a.sidebarPick.Peek() != "history" {
		t.Fatalf("could not switch to History while busy: %q", a.sidebarPick.Peek())
	}
	if !tt.HasText("获取中…") {
		t.Fatal("busy task label disappeared after switching to History")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "取消"); !ok {
		t.Fatal("network cancel disappeared after switching to History")
	}
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if a.sidebarPick.Peek() != "working" {
		t.Fatalf("could not switch back to Working Copy while busy: %q", a.sidebarPick.Peek())
	}
	if a.busyCount.Peek() != 1 {
		t.Fatal("view switch ended the in-flight network write")
	}

	if err := tt.Click("取消"); err != nil {
		t.Fatalf("click busy cancel: %v", err)
	}
	<-cancellationSeen
	tt.Frame()
	if !a.busyCanceling.Peek() || a.busyLabel.Peek() != "正在取消…" {
		t.Fatalf("canceling state = %v label=%q", a.busyCanceling.Peek(), a.busyLabel.Peek())
	}
	if !tt.HasText("正在取消…") {
		t.Fatal("canceling label is not visible")
	}
	close(allowCancelReturn)
	waitTesterUntil(t, tt, "canceled fetch finishes", func() bool { return a.busyCount.Peek() == 0 })
	tt.Frame()
	if a.errorDialogOpen.Peek() {
		t.Fatal("canceling a network write opened the error dialog")
	}
	if a.lastNotice.Peek() != "已取消" {
		t.Fatalf("cancel notice = %q", a.lastNotice.Peek())
	}
	if a.busyVisible.Peek() || tt.HasText("获取中…") || tt.HasText("正在取消…") {
		t.Fatal("busy area remained visible after the canceled write")
	}

	localRelease := make(chan struct{})
	localStarted := make(chan struct{})
	a.runWrite("commit", "提交中…", false, nil, func(context.Context) error {
		close(localStarted)
		<-localRelease
		return nil
	})
	<-localStarted
	tt.Frame()
	clock.Advance(150 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("提交中…") {
		t.Fatalf("local busy task label missing at 150 ms: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "取消"); ok {
		t.Fatal("local write exposed the network cancel button")
	}
	close(localRelease)
	waitTesterUntil(t, tt, "local write finishes", func() bool { return a.busyCount.Peek() == 0 })
	tt.Frame()
	if a.busyVisible.Peek() || tt.HasText("提交中…") {
		t.Fatal("local busy task label remained after finish")
	}
}
