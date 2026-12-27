package media

import (
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/dhowden/tag"
	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/flac"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/vorbis"
)

func TestReplayGainTags(t *testing.T) {
	vorbis := map[string]any{
		"REPLAYGAIN_TRACK_GAIN": " -6.25 dB ", "replaygain_track_peak": "0.5",
		"replaygain_album_gain": "-3 dB", "replaygain_album_peak": "0.7",
	}
	mp3 := map[string]any{
		"TXXX":   &tag.Comm{Description: "REPLAYGAIN_TRACK_GAIN", Text: "-6.25 dB\x00"},
		"TXXX_0": &tag.Comm{Description: "replaygain_track_peak", Text: "0.5\x00"},
		"TXXX_1": &tag.Comm{Description: "ReplayGain_Album_Gain", Text: "-3 dB\x00"},
		"TXXX_2": &tag.Comm{Description: "replaygain_album_peak", Text: "0.7\x00"},
	}
	for _, raw := range []map[string]any{vorbis, mp3} {
		g := ParseReplayGain(raw)
		if !g.HasTrack || !g.HasAlbum || g.TrackDB != -6.25 || g.TrackPeak != .5 || g.AlbumDB != -3 || g.AlbumPeak != .7 {
			t.Fatalf("metadata: %+v", g)
		}
		if actual, want := EffectiveVolume(.72, "Track", g), .72*math.Pow(10, -6.25/20); math.Abs(actual-want) > 1e-8 {
			t.Fatalf("track volume %.6f, want %.6f", actual, want)
		}
		if actual, want := EffectiveVolume(.72, "Album", g), .72*math.Pow(10, -3.0/20); math.Abs(actual-want) > 1e-8 {
			t.Fatalf("album volume %.6f, want %.6f", actual, want)
		}
		for _, mode := range []string{"Off", "", "unknown"} {
			if actual := EffectiveVolume(.72, mode, g); actual != .72 {
				t.Fatalf("disabled gain changes volume: %v", actual)
			}
		}
	}
}

func TestReplayGainSafeBounds(t *testing.T) {
	for _, v := range []string{"NaN", "Inf", "100 dB", "-1000", "garbage"} {
		g := ParseReplayGain(map[string]any{"replaygain_track_gain": v})
		if g.HasTrack || g.Multiplier("Track") != 1 {
			t.Fatal(v, g)
		}
	}
	g := ParseReplayGain(map[string]any{
		"TXXX":   &tag.Comm{Description: "replaygain_track_gain", Text: "+12 dB"},
		"TXXX_0": &tag.Comm{Description: "replaygain_track_peak", Text: "0.5"},
	})
	if g.Multiplier("Track") != 2 || g.Multiplier("Album") != 2 {
		t.Fatal("peak limiting/album fallback", g)
	}
	for _, peak := range []string{"0", "-2", "NaN", "Inf", "garbage", "999999"} {
		g := ParseReplayGain(map[string]any{"replaygain_track_gain": "+12 dB", "replaygain_track_peak": peak})
		if g.Multiplier("Track") != 1 {
			t.Fatal("invalid peak should prevent boost", peak, g)
		}
	}
	g = ParseReplayGain(map[string]any{"replaygain_track_gain": "-8 dB"})
	if math.Abs(g.Multiplier("Track")-math.Pow(10, -8.0/20)) > 1e-8 {
		t.Fatal("missing peak should not prevent attenuation")
	}
	if EffectiveVolume(0, "Track", g) != 0 || EffectiveVolume(-1, "Track", g) != 0 || EffectiveVolume(math.NaN(), "Track", g) != 0 || EffectiveVolume(math.Inf(1), "Track", g) != 0 {
		t.Fatal("invalid base volume")
	}
	if Status := (ReplayGain{}).Status("Track"); Status != "No ReplayGain tags" {
		t.Fatal("missing tag should be explicit", Status)
	}
}

// Generates silence in a disposable directory and tags it with ffmpeg when
// available. No copyrighted musical material or external files are used.
func TestReplayGainSilentFiles(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	dir := t.TempDir()
	wav := filepath.Join(dir, "silent.wav")
	const rate, channels, count = 48000, 2, 4800
	payload := make([]byte, 44+count*channels*2)
	copy(payload[0:4], "RIFF")
	binary.LittleEndian.PutUint32(payload[4:8], uint32(len(payload)-8))
	copy(payload[8:16], "WAVEfmt ")
	binary.LittleEndian.PutUint32(payload[16:20], 16)
	binary.LittleEndian.PutUint16(payload[20:22], 1)
	binary.LittleEndian.PutUint16(payload[22:24], channels)
	binary.LittleEndian.PutUint32(payload[24:28], rate)
	binary.LittleEndian.PutUint32(payload[28:32], rate*channels*2)
	binary.LittleEndian.PutUint16(payload[32:34], channels*2)
	binary.LittleEndian.PutUint16(payload[34:36], 16)
	copy(payload[36:40], "data")
	binary.LittleEndian.PutUint32(payload[40:44], uint32(len(payload)-44))
	if err := os.WriteFile(wav, payload, 0600); err != nil {
		t.Fatal(err)
	}

	for _, ext := range []string{"flac", "ogg", "mp3"} {
		t.Run(ext, func(t *testing.T) {
			path := filepath.Join(dir, "silent."+ext)
			out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-i", wav, "-metadata", "REPLAYGAIN_TRACK_GAIN=-6.25 dB", "-metadata", "REPLAYGAIN_TRACK_PEAK=0.5", path).CombinedOutput()
			if err != nil {
				t.Skipf("ffmpeg encoder unavailable: %v (%s)", err, out)
			}
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			m, err := tag.ReadFrom(f)
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
			g := ParseReplayGain(m.Raw())
			if !g.HasTrack || g.TrackDB != -6.25 || g.TrackPeak != .5 {
				t.Fatalf("tag parse failed: %+v, raw: %+v", g, m.Raw())
			}
			f, err = os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			p, err := audio.OpenStream(f)
			if err != nil {
				f.Close()
				t.Fatal(err)
			}
			defer p.Close()
			p.SetVolume(EffectiveVolume(.72, "Track", g))
			if want := .72 * math.Pow(10, -6.25/20); math.Abs(p.Volume()-want) > 1e-8 {
				t.Fatalf("player volume %v, want %v", p.Volume(), want)
			}
		})
	}
}
