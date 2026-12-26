package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestTransportStoreBinding(t *testing.T) {
	dir := t.TempDir()
	v, s := loadStateStore(dir, settings{Last: "same", Volume: .7})
	if s.transportReady(v.Last) || s.saveTransport(dir, v.Last, time.Second, .8) == nil {
		t.Fatal("accepted unsaved base")
	}
	if err := s.save(dir, v); err != nil {
		t.Fatal(err)
	}
	before := stateReadFixture(t, dir, statePrimary)
	hash := sha256.Sum256(before)
	if base, ok := s.fingerprint(); !ok || base != hex.EncodeToString(hash[:]) {
		t.Fatal("incorrect exact byte binding", base, ok)
	}
	if err := s.saveTransport(dir, v.Last, 23*time.Second, .25); err != nil {
		t.Fatal(err)
	}
	if err := s.saveTransport(dir, "other", time.Second, .5); err == nil {
		t.Fatal("track identity mismatch accepted")
	}
	if err := s.saveTransport(dir, v.Last, -1, .5); err == nil {
		t.Fatal("negative seek accepted")
	}
	if err := s.saveTransport(dir, v.Last, time.Second, math.NaN()); err == nil {
		t.Fatal("NaN accepted")
	}
	restore, rs := loadStateStore(dir, settings{})
	if restore.Last != v.Last || restore.Position != 23*time.Second || restore.Volume != .25 || rs.blocked {
		t.Fatal("matching sidecar not restored", restore.Position, restore.Volume, rs)
	}
	if !bytes.Equal(stateReadFixture(t, dir, statePrimary), before) {
		t.Fatal("sidecar modified primary")
	}
	if st, err := os.Stat(filepath.Join(dir, transportName)); err != nil || runtime.GOOS != "windows" && st.Mode().Perm()&0077 != 0 {
		t.Fatal("not private", st, err)
	}
	v.Last = "other"
	v.Position = time.Minute
	if err := s.save(dir, v); err != nil {
		t.Fatal(err)
	}
	restore, _ = loadStateStore(dir, settings{})
	if restore.Last != "other" || restore.Position != time.Minute || restore.Volume != .7 {
		t.Fatal("stale sidecar applied")
	}
	// Reverting to exact earlier state bytes must not resurrect old sidecar.
	v.Last = "same"
	v.Position = 0
	if err := s.save(dir, v); err != nil {
		t.Fatal(err)
	}
	restore, _ = loadStateStore(dir, settings{})
	if restore.Position != 0 || restore.Volume != .7 {
		t.Fatal("old checkpoint resurrected", restore.Position, restore.Volume)
	}
}

func TestTransportStoreRejectMalformedStaleAndSymlink(t *testing.T) {
	dir := t.TempDir()
	v, s := loadStateStore(dir, settings{Last: "track", Volume: .5})
	if err := s.save(dir, v); err != nil {
		t.Fatal(err)
	}
	base, _ := s.fingerprint()
	for _, data := range []string{
		fmt.Sprintf(`{"Base":"%s","Last":"other","Position":1,"Volume":0.8}`, base),
		fmt.Sprintf(`{"Base":"%s","Last":"track","Position":1,"Volume":0.8,"volume":0.1}`, base),
		fmt.Sprintf(`{"Base":"%s","Last":"track","Position":1}`, base),
		fmt.Sprintf(`{"Base":"%s","Last":"track","Position":null,"Volume":0.8}`, base),
		fmt.Sprintf(`{"Base":"%s","Last":"track","Position":1,"Volume":1.8}`, base),
		fmt.Sprintf(`{"Base":"%s","Last":"track","Position":-1,"Volume":0.8}`, base),
		fmt.Sprintf(`{"Base":"%s","Last":"track","Position":1,"Volume":0.8}{}`, base),
		"{",
		string(bytes.Repeat([]byte(" "), maxTransportBytes+1)),
	} {
		stateWriteFixture(t, dir, transportName, []byte(data))
		got, _ := loadStateStore(dir, settings{})
		if got.Position != v.Position || got.Volume != v.Volume {
			t.Fatal("invalid sidecar applied", data[:min(80, len(data))])
		}
	}
	os.Remove(filepath.Join(dir, transportName))
	target := filepath.Join(dir, "unrelated")
	data, _ := json.Marshal(transportCheckpoint{Base: base, Last: "track", Position: time.Second, Volume: .9})
	stateWriteFixture(t, dir, "unrelated", data)
	if err := os.Symlink(target, filepath.Join(dir, transportName)); err == nil {
		got, _ := loadStateStore(dir, settings{})
		if got.Volume != .5 || s.saveTransport(dir, "track", time.Second, .9) == nil {
			t.Fatal("symlink accepted")
		}
		if !bytes.Equal(stateReadFixture(t, dir, "unrelated"), data) {
			t.Fatal("symlink target modified")
		}
		os.Remove(filepath.Join(dir, transportName))
	}
	if err := os.Mkdir(filepath.Join(dir, transportName), 0700); err != nil {
		t.Fatal(err)
	}
	if s.saveTransport(dir, "track", time.Second, .9) == nil {
		t.Fatal("directory accepted")
	}
}

func TestTransportStoreExternalGenerationAndBlocked(t *testing.T) {
	dir := t.TempDir()
	v, s := loadStateStore(dir, settings{Last: "track", Volume: .5})
	if err := s.save(dir, v); err != nil {
		t.Fatal(err)
	}
	if err := s.saveTransport(dir, "track", time.Second, .8); err != nil {
		t.Fatal(err)
	}
	before := stateReadFixture(t, dir, transportName)
	// Different raw bytes with equivalent settings are still a different
	// generation; preserve exact-byte binding, no stat-only shortcuts.
	raw := append(stateReadFixture(t, dir, statePrimary), '\n')
	stateWriteFixture(t, dir, statePrimary, raw)
	if s.saveTransport(dir, "track", 2*time.Second, .9) == nil {
		t.Fatal("changed generation accepted")
	}
	if !bytes.Equal(before, stateReadFixture(t, dir, transportName)) {
		t.Fatal("stale checkpoint overwritten")
	}
	got, _ := loadStateStore(dir, settings{})
	if got.Volume != .5 || got.Position != 0 {
		t.Fatal("old sidecar applied after byte change")
	}
	// Unknown fields introduced externally must still be validated and
	// cannot be replaced simply because a known generation existed.
	stateWriteFixture(t, dir, statePrimary, []byte(`{"Volume":0.5,"Unknown":true}`))
	if s.save(dir, v) == nil || !s.blocked {
		t.Fatal("unknown external generation bypassed validation")
	}
	if s.saveTransport(dir, "track", time.Second, .8) == nil {
		t.Fatal("blocked transport write")
	}
	if !bytes.Equal(before, stateReadFixture(t, dir, transportName)) {
		t.Fatal("blocked transport changed bytes")
	}
}

func TestTransportStoreIdenticalFullSaveClearsSidecar(t *testing.T) {
	dir := t.TempDir()
	v, s := loadStateStore(dir, settings{Last: "track", Volume: .5})
	if err := s.save(dir, v); err != nil {
		t.Fatal(err)
	}
	if err := s.save(dir, v); err != nil {
		t.Fatal(err)
	} // make valid backup
	if err := s.saveTransport(dir, "track", time.Second, .8); err != nil {
		t.Fatal(err)
	}
	if err := s.save(dir, v); err != nil {
		t.Fatal(err)
	}
	got, _ := loadStateStore(dir, settings{})
	if got.Position != 0 || got.Volume != .5 {
		t.Fatal("identical full generation overridden")
	}
}

func BenchmarkTransportStoreScale(b *testing.B) {
	for _, n := range []int{10000, 50000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			dir := b.TempDir()
			v, s := loadStateStore(dir, settings{Volume: .7, Last: "track"})
			v.Queue = make([]string, n)
			v.Likes = make(map[string]bool, n)
			v.MetadataOverrides = make(map[string]metadataOverride, n)
			for i := range n {
				key := fmt.Sprintf("/music/Collection/Album %06d/Track with longer synthetic name %06d.wav", i/12, i)
				v.Queue[i] = key
				v.Likes[key] = true
				v.MetadataOverrides[key] = metadataOverride{}
			}
			if err := s.save(dir, v); err != nil {
				b.Fatal(err)
			}
			if err := s.save(dir, v); err != nil {
				b.Fatal(err)
			}
			st, _ := os.Stat(filepath.Join(dir, statePrimary))
			b.ReportMetric(float64(st.Size()), "base-bytes")
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := s.saveTransport(dir, "track", time.Duration(i)*time.Second, .7); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestTransportStoreRecoveredPreviousNeedsFullSave(t *testing.T) {
	dir := t.TempDir()
	v, s := loadStateStore(dir, settings{Last: "track", Volume: .5})
	if err := s.save(dir, v); err != nil {
		t.Fatal(err)
	}
	v.Volume = .8
	if err := s.save(dir, v); err != nil {
		t.Fatal(err)
	}
	stateWriteFixture(t, dir, statePrimary, []byte("{"))
	recovered, r := loadStateStore(dir, settings{})
	if recovered.Volume != .5 || r.blocked || r.transportReady(recovered.Last) {
		t.Fatal("recovered prior incorrectly ready", recovered.Volume, r)
	}
	if err := r.saveTransport(dir, "track", time.Second, .9); err == nil {
		t.Fatal("sidecar overwrote recovered state")
	}
	if err := r.save(dir, recovered); err != nil {
		t.Fatal(err)
	}
	if !r.transportReady(recovered.Last) {
		t.Fatal("successful recovery save not bound")
	}
	if err := r.saveTransport(dir, "track", time.Second, .9); err != nil {
		t.Fatal(err)
	}
	got, _ := loadStateStore(dir, settings{})
	if got.Volume != .9 || got.Position != time.Second {
		t.Fatal("sidecar after recovery", got)
	}
}
