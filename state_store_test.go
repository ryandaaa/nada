package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func stateWriteFixture(t *testing.T, dir, name string, b []byte) {
	t.Helper()
	if e := os.WriteFile(filepath.Join(dir, name), b, 0600); e != nil {
		t.Fatal(e)
	}
}

func stateReadFixture(t *testing.T, dir, name string) []byte {
	t.Helper()
	b, e := os.ReadFile(filepath.Join(dir, name))
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func TestStateStoreGenerations(t *testing.T) {
	dir := t.TempDir()
	defaults := settings{Volume: .72}
	v, s := loadStateStore(dir, defaults)
	if v.Volume != .72 || s.blocked || s.warning != "" {
		t.Fatal(v.Volume, s)
	}
	v.Volume = .4
	v.Likes = map[string]bool{"fixture": true}
	if e := s.save(dir, v); e != nil {
		t.Fatal(e)
	}
	first := stateReadFixture(t, dir, statePrimary)
	v.Volume = .9
	if e := s.save(dir, v); e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(first, stateReadFixture(t, dir, statePrevious)) {
		t.Fatal("previous does not match valid generation")
	}
	if restored, st := loadStateStore(dir, defaults); restored.Volume != .9 || !restored.Likes["fixture"] || st.blocked {
		t.Fatal(restored, st)
	}
	for _, name := range []string{statePrimary, statePrevious} {
		st, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm()&0077 != 0 && runtime.GOOS != "windows" {
			t.Fatal("private state permissions", st.Mode())
		}
	}
}

func TestStateStoreRecoverAndQuarantine(t *testing.T) {
	dir := t.TempDir()
	stateWriteFixture(t, dir, statePrevious, []byte(`{"Volume":0.31,"Likes":{"old":true}}`))
	damaged := []byte(`{"Volume":`)
	stateWriteFixture(t, dir, statePrimary, damaged)
	v, s := loadStateStore(dir, settings{Volume: .72})
	if v.Volume != .31 || !v.Likes["old"] || s.blocked || !strings.Contains(s.warning, "Recovered") {
		t.Fatal(v, s)
	}
	v.Volume = .62
	// Inject failure before corrupt original would be quarantined.
	if e := os.Mkdir(filepath.Join(dir, "state.tmp"), 0700); e != nil {
		t.Fatal(e)
	}
	if s.save(dir, v) == nil {
		t.Fatal("failed temp write accepted")
	}
	if !bytes.Equal(stateReadFixture(t, dir, statePrimary), damaged) {
		t.Fatal("damaged bytes changed")
	}
	os.Remove(filepath.Join(dir, "state.tmp"))
	if e := s.save(dir, v); e != nil {
		t.Fatal(e)
	}
	if got := stateReadFixture(t, dir, statePrevious); !bytes.Contains(got, []byte("0.31")) {
		t.Fatal("valid previous overwritten")
	}
	q, _ := filepath.Glob(filepath.Join(dir, "state-quarantine-*", statePrimary))
	if len(q) != 1 || !bytes.Equal(stateReadFixture(t, filepath.Dir(q[0]), statePrimary), damaged) {
		t.Fatal("damaged data not preserved")
	}
	v2, s2 := loadStateStore(dir, settings{})
	if v2.Volume != .62 || s2.blocked {
		t.Fatal(v2, s2)
	}
}

func TestStateStoreBlockedBothInvalid(t *testing.T) {
	for _, tc := range []struct {
		name              string
		primary, previous []byte
	}{
		{"corrupt", []byte("{"), []byte("[]")},
		{"unknown version", []byte(`{"Volume":0.3,"newFeature":true}`), nil},
		{"duplicate", []byte(`{"Volume":0.3,"volume":0.7}`), nil},
		{"nested duplicate", []byte(`{"Likes":{"x":true,"x":false}}`), nil},
		{"null", []byte("null"), nil},
		{"trailing", []byte("{}{}"), nil},
		{"invalid utf8", []byte{'{', '"', 'X', '"', ':', '"', 0xff, '"', '}'}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			stateWriteFixture(t, dir, statePrimary, tc.primary)
			if tc.previous != nil {
				stateWriteFixture(t, dir, statePrevious, tc.previous)
			}
			v, s := loadStateStore(dir, settings{Volume: .72})
			if v.Volume != .72 || !s.blocked || s.warning == "" {
				t.Fatal(v, s)
			}
			if s.save(dir, v) == nil {
				t.Fatal("blocked write accepted")
			}
			if !bytes.Equal(tc.primary, stateReadFixture(t, dir, statePrimary)) {
				t.Fatal("original lost")
			}
			if tc.previous != nil && !bytes.Equal(tc.previous, stateReadFixture(t, dir, statePrevious)) {
				t.Fatal("previous lost")
			}
		})
	}
}

func TestStateStoreOversizeSymlinkAndInterrupted(t *testing.T) {
	dir := t.TempDir()
	f, e := os.Create(filepath.Join(dir, statePrimary))
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(maxStateBytes + 1); e != nil {
		t.Fatal(e)
	}
	f.Close()
	_, s := loadStateStore(dir, settings{})
	if !s.blocked {
		t.Fatal("oversized primary accepted")
	}
	if e := os.Remove(filepath.Join(dir, statePrimary)); e != nil {
		t.Fatal(e)
	}
	stateWriteFixture(t, dir, "unrelated", []byte(`{"Volume":0.7}`))
	if e := os.Symlink(filepath.Join(dir, "unrelated"), filepath.Join(dir, statePrimary)); e == nil {
		_, s = loadStateStore(dir, settings{})
		if !s.blocked {
			t.Fatal("symlink accepted")
		}
		if e = s.save(dir, settings{}); e == nil {
			t.Fatal("symlink write accepted")
		}
		os.Remove(filepath.Join(dir, statePrimary))
	}
	stateWriteFixture(t, dir, "state.tmp", []byte(`{"Volume":0.8}`))
	_, s = loadStateStore(dir, settings{})
	if !s.blocked {
		t.Fatal("only interrupted generation may get erased")
	}
	if e = s.save(dir, settings{}); e == nil {
		t.Fatal("interrupted write accepted")
	}
}

func TestStateStoreBackupFailurePreservesCurrent(t *testing.T) {
	dir := t.TempDir()
	v, s := loadStateStore(dir, settings{Volume: .7})
	if e := s.save(dir, v); e != nil {
		t.Fatal(e)
	}
	before := stateReadFixture(t, dir, statePrimary)
	if e := os.Mkdir(filepath.Join(dir, "state.previous.tmp"), 0700); e != nil {
		t.Fatal(e)
	}
	v.Volume = .8
	if e := s.save(dir, v); e == nil {
		t.Fatal("backup failure ignored")
	}
	if !bytes.Equal(before, stateReadFixture(t, dir, statePrimary)) {
		t.Fatal("current overwritten without backup")
	}
	if _, e := os.Stat(filepath.Join(dir, "state.tmp")); !os.IsNotExist(e) {
		t.Fatal("temporary state left after failure")
	}
	os.Remove(filepath.Join(dir, "state.previous.tmp"))
	stateWriteFixture(t, dir, statePrevious, []byte("{"))
	if e := s.save(dir, v); e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(before, stateReadFixture(t, dir, statePrevious)) {
		t.Fatal("valid backup not stored")
	}
	q, _ := filepath.Glob(filepath.Join(dir, "state-quarantine-*", statePrevious))
	if len(q) != 1 || string(stateReadFixture(t, filepath.Dir(q[0]), statePrevious)) != "{" {
		t.Fatal("corrupt backup not preserved")
	}
}

func TestStateStoreAppIntegration(t *testing.T) {
	dir := t.TempDir()
	a := newApp(dir)
	a.Volume = .43
	a.save()
	a.Volume = .84
	a.save()
	stateWriteFixture(t, dir, statePrimary, []byte("{"))
	recovered := newApp(dir)
	if recovered.Volume != .43 || !strings.Contains(recovered.msg, "Recovered") {
		t.Fatal("newApp did not restore previous settings", recovered.Volume, recovered.msg)
	}
	recovered.Volume = .56
	recovered.save()
	if got := newApp(dir); got.Volume != .56 {
		t.Fatal("app did not persist new valid generation", got.Volume)
	}
}
