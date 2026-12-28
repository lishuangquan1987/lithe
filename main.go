package main

import (
	"log"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	page  = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(24))
	title = s.Of(s.FontSize(34), s.FontWeight(s.Bold))
	tag   = s.Of(s.FontSize(16), s.TextColor(s.Palette.TextMuted))
	note  = s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
)

// view is the starting point of the Lithe window. Milestone M1 replaces this
// welcome screen with the repository workspace; see docs/roadmap.md.
func view() {
	ui.Column().Style(page).Children(func() {
		ui.Text("Lithe").Style(title)
		ui.Text("A light, native Git client.").Style(tag)
		ui.Text("Scaffolding and design docs are in place — the workspace is next.").Style(note)
	})
}

func main() {
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "Lithe",
			Width:     1080,
			Height:    700,
			MinWidth:  720,
			MinHeight: 480,
			// Opens where the user left it last time.
			StateKey: "main",
			// The window shows the interface MyGo draws, not a web page.
			Content: ui.View(view),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
