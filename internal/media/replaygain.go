package media

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/dhowden/tag"
)

// ReplayGain represents tag-based normalization, preserving missing-vs-zero.
type ReplayGain struct {
	TrackDB, AlbumDB     float64
	TrackPeak, AlbumPeak float64
	HasTrack, HasAlbum   bool
}

func parseDB(v string) (float64, bool) {
	v = strings.Trim(v, "\x00 \t\r\n")
	if strings.HasSuffix(strings.ToLower(v), "db") {
		v = strings.TrimSpace(v[:len(v)-2])
	}
	x, err := strconv.ParseFloat(v, 64)
	return x, err == nil && !math.IsNaN(x) && !math.IsInf(x, 0) && x >= -60 && x <= 30
}
func parsePeak(v string) float64 {
	x, err := strconv.ParseFloat(strings.Trim(v, "\x00 \t\r\n"), 64)
	if err != nil || math.IsNaN(x) || math.IsInf(x, 0) || x <= 0 || x > 64 {
		return 0
	}
	return x
}
func ParseReplayGain(raw map[string]any) ReplayGain {
	values := map[string]string{}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	// Canonical FLAC/Ogg keys win over optional ID3 TXXX (sorted order).
	for _, k := range keys {
		switch v := raw[k].(type) {
		case string:
			name := strings.ToLower(strings.TrimSpace(k))
			if strings.HasPrefix(name, "replaygain_") {
				if _, ok := values[name]; !ok {
					values[name] = v
				}
			}
		}
	}
	for _, k := range keys {
		switch v := raw[k].(type) {
		case *tag.Comm:
			if v == nil {
				continue
			}
			if strings.HasPrefix(strings.ToUpper(k), "TXXX") || strings.HasPrefix(strings.ToUpper(k), "TXX") {
				name := strings.ToLower(strings.TrimSpace(v.Description))
				if _, ok := values[name]; !ok {
					values[name] = v.Text
				}
			}
		}
	}
	var g ReplayGain
	g.TrackDB, g.HasTrack = parseDB(values["replaygain_track_gain"])
	g.AlbumDB, g.HasAlbum = parseDB(values["replaygain_album_gain"])
	g.TrackPeak = parsePeak(values["replaygain_track_peak"])
	g.AlbumPeak = parsePeak(values["replaygain_album_peak"])
	return g
}

// Multiplier uses album gain when present, otherwise track. Missing gain
// stays unity. Missing peak conservatively disables boosts.
func (g ReplayGain) Multiplier(mode string) float64 {
	var db, peak float64
	switch mode {
	case "Album":
		if g.HasAlbum {
			db, peak = g.AlbumDB, g.AlbumPeak
			break
		}
		fallthrough
	case "Track":
		if g.HasTrack {
			db, peak = g.TrackDB, g.TrackPeak
			break
		}
		return 1
	default:
		return 1
	}
	gain := math.Pow(10, db/20)
	if peak > 0 {
		gain = min(gain, 1/peak)
	} else {
		gain = min(gain, 1)
	}
	return gain
}

// Status describes the applied gain, rather than the unbounded tag value.
func (g ReplayGain) Status(mode string) string {
	if mode != "Track" && mode != "Album" {
		return "Off"
	}
	if (mode == "Track" && !g.HasTrack) || (mode == "Album" && !g.HasAlbum && !g.HasTrack) {
		return "No ReplayGain tags"
	}
	return fmt.Sprintf("%+.1f dB", 20*math.Log10(g.Multiplier(mode)))
}

// EffectiveVolume combines Nada's saved control with tag normalization. It
// does not change the user volume, the media file, or the decoded PCM.
func EffectiveVolume(volume float64, mode string, metadata ReplayGain) float64 {
	if math.IsNaN(volume) || math.IsInf(volume, 0) {
		return 0
	}
	return min(max(volume, 0), 1) * metadata.Multiplier(mode)
}
