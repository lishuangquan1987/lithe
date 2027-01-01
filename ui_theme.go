package main

import (
	"github.com/egoist/mygo/style"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

// themeToken maps the one configured theme choice to the ant token applied
// once at the root view. In M1 "system" means the appearance read at startup;
// MyGo has no appearance-change signal to follow it live.
func themeToken(mode string, systemDark bool, followSystem bool) *ant.AntToken {
	dark := systemDark
	switch mode {
	case "light":
		dark = false
	case "dark":
		dark = true
	}
	opts := []ant.ThemeOption{ant.WithDensity(ant.Compact)}
	if followSystem {
		opts = append(opts, ant.WithFollowSystem())
	}
	if dark {
		return ant.Dark(opts...)
	}
	return ant.Light(opts...)
}

// graphPalette is the eight lane colours from docs/data-model.md §5. It is the
// only place these hex values live; the graph drawing code reads it by index.
func graphPalette(dark bool) [8]style.Color {
	if dark {
		return [8]style.Color{
			style.Hex("#3c89e8"),
			style.Hex("#13c2c2"),
			style.Hex("#52c41a"),
			style.Hex("#faad14"),
			style.Hex("#9254de"),
			style.Hex("#f759ab"),
			style.Hex("#ff7a45"),
			style.Hex("#597ef7"),
		}
	}
	return [8]style.Color{
		style.Hex("#1677ff"),
		style.Hex("#13c2c2"),
		style.Hex("#52c41a"),
		style.Hex("#faad14"),
		style.Hex("#722ed1"),
		style.Hex("#eb2f96"),
		style.Hex("#fa541c"),
		style.Hex("#2f54eb"),
	}
}
