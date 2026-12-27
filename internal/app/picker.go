package app

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"nada/internal/assets"
	"slices"
	"strings"
	"time"
)

type pickerState struct {
	modal, creating                       bool
	findList, newName, validation, latest string
	targets                               []string
	pending                               []playlist
	changes                               map[string]bool
	art                                   []ui.ImageSource
	opened                                time.Time
}

func (s screen) openPicker(k string) {
	pick := pickerState{modal: true, changes: map[string]bool{}, opened: time.Now()}
	if k == "" || s.selected[k] {
		for _, v := range s.visible() {
			if s.selected[v] {
				pick.targets = append(pick.targets, v)
			}
		}
	} else {
		pick.targets = []string{k}
	}
	if len(pick.targets) == 0 {
		return
	}
	for _, p := range s.Lists {
		if p.SmartQuery != "" {
			continue
		}
		if p.Name == s.LastList {
			pick.pending = append([]playlist{p}, pick.pending...)
		} else {
			pick.pending = append(pick.pending, p)
		}
	}
	for _, key := range pick.targets[:min(3, len(pick.targets))] {
		origKey := key
		img := s.artwork
		if key != s.Last {
			img = nil
			if tmp := s.cachedTrackPath(key); tmp != "" {
				key = tmp
			}
			if !strings.HasPrefix(key, "tg:") {
				scratch := app{}
				img = scratch.albumArt(key)
			}
		}
		if override, _ := s.metadataArt(origKey); override != nil {
			img = override
		}
		pick.art = append(pick.art, img)
	}
	s.pickerState = pick
}
func (p *pickerState) create() {
	name := strings.TrimSpace(p.newName)
	if name == "" {
		p.validation = "Enter a name."
		return
	}
	for _, v := range p.pending {
		if strings.EqualFold(v.Name, name) {
			p.validation = "This name is taken."
			return
		}
	}
	p.pending = append([]playlist{{Name: name, Offset: .5}}, p.pending...)
	p.changes[name] = true
	p.latest = name
	p.creating = false
	p.validation = ""
	p.newName = ""
	p.findList = ""
}
func (p *pickerState) membership(pl playlist) (bool, bool) {
	if v, changed := p.changes[pl.Name]; changed {
		return v, false
	}
	count := 0
	if len(p.targets) <= 8 {
		// The usual single-track picker avoids allocating a playlist-sized
		// map just to test one member.
		for _, k := range p.targets {
			if slices.Contains(pl.Songs, k) {
				count++
			}
		}
	} else if len(p.targets) < len(pl.Songs) {
		// Build the smaller side, keeping duplicate target counts to preserve
		// membership semantics. Delete on first match for duplicate songs.
		targets := make(map[string]int, len(p.targets))
		for _, k := range p.targets {
			targets[k]++
		}
		for _, k := range pl.Songs {
			if n := targets[k]; n != 0 {
				count += n
				delete(targets, k)
			}
			if len(targets) == 0 {
				break
			}
		}
	} else {
		members := make(map[string]bool, len(pl.Songs))
		for _, k := range pl.Songs {
			members[k] = true
		}
		for _, k := range p.targets {
			if members[k] {
				count++
			}
		}
	}
	return count == len(p.targets), count > 0 && count < len(p.targets)
}
func (a *app) commitPicker() {
	for _, pl := range a.pending {
		if pl.SmartQuery != "" || slices.ContainsFunc(a.Lists, func(current playlist) bool { return current.Name == pl.Name && current.SmartQuery != "" }) {
			continue
		}
		v, changed := a.changes[pl.Name]
		if !changed {
			continue
		}
		if v {
			// Preserve playlist order, existing duplicates (legacy states), and
			// the selection's order for newly added tracks.
			members := make(map[string]bool, len(pl.Songs)+len(a.targets))
			for _, k := range pl.Songs {
				members[k] = true
			}
			for _, k := range a.targets {
				if !members[k] {
					pl.Songs = append(pl.Songs, k)
					members[k] = true
				}
			}
		} else {
			targets := make(map[string]bool, len(a.targets))
			for _, k := range a.targets {
				targets[k] = true
			}
			pl.Songs = slices.DeleteFunc(pl.Songs, func(k string) bool { return targets[k] })
		}

		exists := false
		for i := range a.Lists {
			if a.Lists[i].Name == pl.Name {
				a.Lists[i] = pl
				exists = true
				break
			}
		}
		if !exists {
			a.Lists = append(a.Lists, pl)
		}
	}
	if a.latest != "" {
		a.LastList = a.latest
	}
	a.selected = nil
	a.pickerState = pickerState{}
	a.save()
}
func (s screen) modalView() {
	c := s.c
	if s.notice != "" && time.Now().Before(s.until) && (s.removed.key == "" || time.Now().After(s.removed.until)) {
		remain := float32(time.Until(s.until).Seconds() / 2.2)
		ui.Row(c).Absolute().Left(max(36, s.sidebarW+28)).Bottom(112).Height(48).Radius(14).Padding(0, 18).Clip().Background(s.ink).AlignItems(ui.Center).Children(func() {
			s.text(s.notice).TextColor(s.paper)
			ui.Row(c).Absolute().Left(0).Bottom(0).WidthPercent(100 * remain).Height(3).Background(s.mut)
		})
		c.After(40 * time.Millisecond)
	}
	if !s.modal {
		return
	}
	w, h := c.Size()
	width := min(980, w*.85)
	height := min(665, h*.8)
	ui.DialogBase(c, &s.modal, func(back, panel ui.Element) {
		progress := min(1, float32(time.Since(s.opened).Seconds()/.18))
		if c.Preferences().ReduceMotion {
			progress = 1
		}
		if progress < 1 {
			c.After(16 * time.Millisecond)
		}
		factor := .97 + .03*progress
		back.Background(ui.RGBA(7, 10, 19, .5*progress))
		panel.Label("Add to playlist").Size(width, height).Background(s.paper).Radius(30).Padding(12).Shadow(0, 16, 45, 1, ui.RGBA(0, 0, 0, .24)).Opacity(progress).Scale(factor, factor)
		ui.Row(c).Fill().AlignItems(ui.Stretch).Gap(12).Children(func() {
			left := width * .34
			piece := min(left-42, height*.48)
			ui.Column(c).Width(left).Radius(22).Clip().Background(s.bg).Center().Gap(22).Padding(14).Children(func() {
				ui.Column(c).Size(piece, piece).Children(func() {
					for i := len(s.art) - 1; i >= 0; i-- {
						offset := float32(i) * 9
						tile := ui.Row(c).Absolute().Left(offset).Top(-offset).Size(piece, piece).Radius(15).Clip().Background(s.paper.Mix(s.mut, float32(i)*.22)).Center().Shadow(0, 5, 15, 0, ui.RGBA(0, 0, 0, .12))
						tile.Children(func() {
							if s.art[i] != nil {
								ui.Image(c, s.art[i]).Fill().Fit(ui.Cover)
							} else {
								ui.Icon(c, assets.Symbols["Nada"]).Size(46, 46).TextColor(s.mut)
							}
						})
					}
				})
				t := s.songs[s.targets[0]]
				ui.Column(c).Width(piece).Gap(4).Children(func() {
					if len(s.targets) > 1 {
						s.head(fmt.Sprintf("%d songs", len(s.targets)))
						s.text(t.Title + " and more").TextColor(s.mut)
					} else {
						s.head(t.Title)
						s.text(t.Artist).TextColor(s.mut)
					}
				})
			})
			ui.Column(c).Grow(1).Basis(0).Padding(10, 12, 10, 6).Gap(14).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					s.text("Add to playlist").Font("Onest Bold").FontSize(26).Grow(1)
					s.button("Close", "", false, func() { s.modal = false })
				})
				ui.TextInput(c, &s.findList).Label("Find a playlist").Font("Onest").TextColor(s.ink).Placeholder("Find a playlist").Height(44).Padding(0, 16).Radius(22).Background(s.soft).BorderWidth(0)
				var filtered []playlist
				for _, p := range s.pending {
					if strings.Contains(strings.ToLower(p.Name), strings.ToLower(s.findList)) {
						filtered = append(filtered, p)
					}
				}
				ui.Scroll(c).Grow(1).Basis(0).Gap(12).Children(func() {
					if len(filtered) == 0 {
						if len(s.pending) == 0 {
							s.text("No playlists yet.")
						} else {
							s.text("No matching playlists")
						}
					}
					for i := 0; i < len(filtered); {
						count := min(2, len(filtered)-i)
						if i == 0 {
							count = 1
						}
						group := filtered[i : i+count]
						big := i == 0
						ui.Row(c).Gap(12).Children(func() {
							for _, pl := range group {
								s.pickTile(pl, big)
							}
						})
						i += count
					}
				})
				if s.validation != "" {
					s.text(s.validation).FontSize(12)
				}
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if s.creating {
						ui.TextInput(c, &s.newName).Label("Playlist name").Placeholder("Playlist name").Background(s.soft).TextColor(s.ink).Height(44).Font("Onest").Grow(1).Basis(0).AutoFocus().OnSubmit(s.create)
						s.action("Create", s.create)
						s.button("Close", "", false, func() { s.creating = false; s.validation = "" })
					} else {
						s.action("Create playlist", func() { s.creating = true })
						ui.Spacer(c)
						s.option("Done", true, func() { s.commitPicker(); s.notify("Playlists updated") })
					}
				})
			})
		})
	})
}
func (s screen) pickTile(p playlist, big bool) {
	c := s.c
	on, partial := s.membership(p)
	height := float32(119)
	if big {
		height = 145
	}
	img := s.cover(p.Cover)
	fg := s.ink
	bg := s.soft
	if on {
		bg = s.bg
	}
	b := ui.Column(c.Key(p.Name)).Height(height).Grow(1).Basis(0).Clip().Radius(17).Background(bg).Padding(14).Justify(ui.End).Cursor(ui.CursorPointer).Label("Select " + p.Name).Focusable().OnClick(func() {
		s.changes[p.Name] = !on
		if !on {
			s.latest = p.Name
		}
	})
	b.Children(func() {
		if img != nil {
			fg = ui.Hex("#ffffff")
			ui.Image(c, img).Absolute().Left(0).Top(0).WidthPercent(100).HeightPercent(100).Fit(ui.Cover).ObjectPosition(.5, float32(p.Offset))
			ui.Row(c).Absolute().Top(0).Left(0).WidthPercent(100).HeightPercent(100).Gradient(ui.Transparent, ui.RGBA(0, 0, 0, .84), 180)
		}
		if b.Hovered() {
			ui.Row(c).Absolute().Top(0).Left(0).WidthPercent(100).HeightPercent(100).Background(ui.RGBA(0, 0, 0, .08))
		}
		color, icon := s.paper, s.ink
		symbol := "Add"
		if on {
			color, icon = s.ink, s.paper
			symbol = "Check"
		} else if partial {
			symbol = "Remove"
		}
		ui.Row(c).Absolute().Top(12).Right(12).Size(30, 30).Center().Radius(15).Background(color).Children(func() { ui.Icon(c, assets.Symbols[symbol]).Size(17, 17).TextColor(icon) })
		ui.Column(c).Absolute().Bottom(14).Left(14).Right(14).Gap(2).Children(func() {
			s.text(p.Name).TextColor(fg).Font("Onest Bold").FontSize(18)
			s.text(countLabel(len(p.Songs))).TextColor(fg).FontSize(12)
		})
	})
}

func countLabel(n int) string {
	if n == 1 {
		return "1 track"
	}
	return fmt.Sprintf("%d tracks", n)
}
