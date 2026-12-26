package main

import (
	"github.com/egoist/mygo/ui"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type line struct {
	at    time.Duration
	words string
}

func lyrics(path string) []line {
	if path == "" || strings.HasPrefix(path, "tg:") {
		return nil
	}
	name := strings.TrimSuffix(path, filepath.Ext(path)) + ".lrc"
	st, e := os.Stat(name)
	if e != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return nil
	}
	data, e := os.ReadFile(name)
	if e != nil {
		return nil
	}
	var out []line
	for _, row := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		var timestamps []time.Duration
		for strings.HasPrefix(row, "[") {
			stamp, rest, ok := strings.Cut(row[1:], "]")
			if !ok {
				break
			}
			row = rest
			mm, ss, ok := strings.Cut(stamp, ":")
			if !ok {
				continue
			}
			m, e := strconv.Atoi(mm)
			sec, err := strconv.ParseFloat(ss, 64)
			if e == nil && err == nil && m >= 0 && m < 10000 && sec >= 0 && sec < 60 {
				timestamps = append(timestamps, time.Duration(m)*time.Minute+time.Duration(sec*1e9))
			}
		}
		for _, at := range timestamps {
			out = append(out, line{at, strings.TrimSpace(row)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].at < out[j].at })
	return out
}
func (s screen) lines() {
	pos := s.Position
	if s.player != nil {
		pos = s.player.Position()
	}
	i := sort.Search(len(s.lyrics), func(j int) bool { return s.lyrics[j].at > pos }) - 1
	ui.Column(s.c).Gap(12).AlignItems(ui.Center).Children(func() {
		for j := i - 1; j <= i+1; j++ {
			v := ""
			if j >= 0 && j < len(s.lyrics) {
				v = s.lyrics[j].words
			}
			el := s.text(v).FontSize(17).TextColor(s.mut).Height(32)
			if j == i {
				el.Font("Onest Bold").TextColor(s.ink).FontSize(22)
			}
			if j >= 0 && j < len(s.lyrics) {
				el.OnClick(func() {
					if s.player != nil {
						s.player.Seek(s.lyrics[j].at)
					}
				})
			}
		}
	})
}
