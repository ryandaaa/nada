package app

import (
	"fmt"
	"nada/internal/assets"
	"time"

	"github.com/egoist/mygo/ui"
)

// The overlay has its own list/scroll state. Interacting with immersive
// lyrics never changes the normal sidebar's Follow preference.
func (a *app) resetStageLyrics() {
	a.stageLyricKey = a.Last
	a.stageLyricIndex = -2
	a.stageLyricList = ui.ListState{}
}

func (a *app) stageLyricsVisible() bool {
	return !a.stageLyricsHidden && len(a.lyrics) != 0
}

func (s screen) stageLyricButton() {
	label, caption := "Find lyrics", "Lyrics"
	if len(s.lyrics) != 0 {
		label = "Show fullscreen lyrics"
		if s.stageLyricsVisible() {
			label = "Hide fullscreen lyrics"
		}
	}
	b := ui.Row(s.c.Key("stage-lyrics-toggle")).Height(38).Padding(10).Gap(8).AlignItems(ui.Center).Radius(24).
		Background(s.soft).Label(label).Tooltip(label).Focusable().Cursor(ui.CursorPointer).OnClick(func() {
		if len(s.lyrics) == 0 {
			s.full(false)
			s.show("Lyrics")
			return
		}
		s.stageLyricsHidden = !s.stageLyricsHidden
		if !s.stageLyricsHidden {
			s.resetStageLyrics()
		}
		s.refresh()
	})
	if s.stageLyricsVisible() || b.Hovered() {
		b.Background(s.sel)
	}
	b.Children(func() {
		ui.Icon(s.c, assets.Symbols["Lyrics"]).Size(17, 17).TextColor(s.ink)
		s.text(caption).FontSize(13)
	})
}

func (s screen) stageLyrics(width, height float32, narrow bool) {
	c := s.c
	w, h := c.Size()
	if s.stageLyricKey != s.Last {
		s.resetStageLyrics()
	}
	pos := s.Position
	if s.player != nil {
		pos = s.trackPosition()
	}
	i := s.activeLyric(pos)
	if s.lyricsTimed && i != s.stageLyricIndex {
		s.stageLyricIndex = i
		s.stageLyricList.ScrollTo(max(0, i), ui.Center)
	}
	// The font and column adapt separately from album art and transport.
	// A real scroll list supports long lines and plain lyrics too.
	font := min(float32(30), max(float32(19), width*.052))
	top := float32(82)
	if !narrow {
		top = min(float32(170), max(float32(82), h*.16))
	}
	column := ui.Column(c.Key("stage-lyrics-column")).Absolute().Right(w * .05).Top(top).Width(width).Height(height).Clip().Gap(8)
	if narrow {
		font = min(font, 25)
	}
	column.Children(func() {
		if !s.lyricsTimed {
			s.text("Lyrics (not synced)").FontSize(12).TextColor(s.mut)
		}
		ui.List(c.Key("stage-lyrics:"+s.Last), &s.stageLyricList, len(s.lyrics), func(j int) {
			l := s.lyrics[j]
			color := s.mut
			if s.lyricsTimed && j != i {
				color = ui.RGBA(220, 225, 235, .66)
			}
			if j == i || !s.lyricsTimed {
				color = s.ink
			}
			line := ui.Text(c, l.words).Font("Onest Bold").FontSize(font).TextColor(color).Padding(10, 0).TextAlign(ui.Start)
			if s.lyricsTimed {
				line.Label(fmt.Sprintf("Fullscreen seek lyric %d", j+1)).Tooltip("Seek to lyric").Focusable().Cursor(ui.CursorPointer).OnClick(func() {
					s.seekTo(s.lyricPosition(j))
					s.stageLyricIndex = -2
				})
				if j == i {
					line.FontSize(min(font+4, 34))
				}
			}
		}).Label("Fullscreen lyric list").Grow(1).Basis(0).Scrollbars(false)
	})
	if s.lyricsTimed && s.player != nil && s.player.Playing() {
		c.After(150 * time.Millisecond)
	}
}
