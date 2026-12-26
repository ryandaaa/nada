package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

const maxStateBytes = 32 << 20

const statePrimary = "state.json"
const statePrevious = "state.previous.json"

type stateStore struct {
	warning   string
	blocked   bool
	baseHash  [sha256.Size]byte
	baseKnown bool
	baseLast  string
	validated [2][sha256.Size]byte
	known     [2]bool
}

type stateGeneration struct {
	value settings
	bytes []byte
	kind  string // missing, valid, corrupt, inaccessible
	hash  [sha256.Size]byte
}

// Reject duplicate (including case-insensitive) object keys. encoding/json
// normally silently overwrites earlier keys, risking destructive data loss.
func stateJSONValue(d *json.Decoder, depth int) error {
	if depth > 64 {
		return errors.New("settings nesting limit")
	}
	token, err := d.Token()
	if err != nil {
		return err
	}
	switch token {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return err
			}
			k, ok := key.(string)
			if !ok {
				return errors.New("invalid key")
			}
			// Only settings struct keys are case-insensitive. Nested maps
			// store paths, which can legitimately differ by case.
			if depth == 0 {
				k = strings.ToLower(k)
			}
			if seen[k] {
				return errors.New("duplicate settings key")
			}
			seen[k] = true
			if err := stateJSONValue(d, depth+1); err != nil {
				return err
			}
		}
		_, err = d.Token()
	case json.Delim('['):
		for d.More() {
			if err := stateJSONValue(d, depth+1); err != nil {
				return err
			}
		}
		_, err = d.Token()
	}
	return err
}

func decodeState(data []byte, defaults settings) (settings, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || len(data) > maxStateBytes || !utf8.Valid(data) || data[0] != '{' {
		return defaults, errors.New("invalid settings object")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := stateJSONValue(d, 0); err != nil {
		return defaults, err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return defaults, errors.New("trailing settings data")
	}
	// Unknown fields can come from newer Nada versions. Do not silently
	// discard them on an older version's next save.
	d = json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&defaults); err != nil {
		return settings{}, err
	}
	return defaults, nil
}

func readStateGeneration(path string, defaults settings) stateGeneration {
	return readStateGenerationKnown(path, defaults, nil)
}

// Only the save path needs bytes but not decoded settings. Exact-byte
// fingerprints of validated generations avoid repeating expensive token
// walks. Loading always decodes, even if the bytes match a previous load.
func readStateGenerationKnown(path string, defaults settings, store *stateStore) stateGeneration {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return stateGeneration{kind: "missing"}
	}
	if err != nil || !info.Mode().IsRegular() {
		return stateGeneration{kind: "inaccessible"}
	}
	if info.Size() > maxStateBytes {
		return stateGeneration{kind: "corrupt"}
	}
	f, err := os.Open(path)
	if err != nil {
		return stateGeneration{kind: "inaccessible"}
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) || !actual.Mode().IsRegular() {
		return stateGeneration{kind: "inaccessible"}
	}
	b, err := io.ReadAll(io.LimitReader(f, maxStateBytes+1))
	if err != nil {
		return stateGeneration{kind: "inaccessible"}
	}
	if len(b) > maxStateBytes {
		return stateGeneration{kind: "corrupt"}
	}
	hash := sha256.Sum256(b)
	if store != nil && store.isValidated(hash) {
		return stateGeneration{bytes: b, kind: "valid", hash: hash}
	}
	value, err := decodeState(b, defaults)
	if err != nil {
		return stateGeneration{kind: "corrupt"}
	}
	return stateGeneration{value: value, bytes: b, kind: "valid", hash: hash}
}

func (s *stateStore) isValidated(hash [sha256.Size]byte) bool {
	for i, h := range s.validated {
		if s.known[i] && h == hash {
			return true
		}
	}
	return false
}

func (s *stateStore) remember(current, previous stateGeneration) {
	for i, g := range []stateGeneration{current, previous} {
		s.known[i] = g.kind == "valid"
		s.validated[i] = g.hash
	}
}
func (s *stateStore) bind(hash [sha256.Size]byte, last string) {
	s.baseHash, s.baseLast, s.baseKnown = hash, last, true
}
func (s *stateStore) fingerprint() (string, bool) {
	if !s.baseKnown {
		return "", false
	}
	return hex.EncodeToString(s.baseHash[:]), true
}

func loadStateStore(dir string, defaults settings) (settings, stateStore) {
	if dir == "" {
		return defaults, stateStore{}
	}
	info, err := os.Lstat(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) || err == nil && !info.IsDir() {
		return defaults, stateStore{warning: "Settings directory is not safe to use.", blocked: true}
	}
	current := readStateGeneration(filepath.Join(dir, statePrimary), defaults)
	prev := readStateGeneration(filepath.Join(dir, statePrevious), defaults)
	var s stateStore
	s.remember(current, prev)
	pick := func(g stateGeneration) (settings, stateStore) {
		s.bind(g.hash, g.value.Last)
		return s.applyTransport(dir, g.value), s
	}
	if current.kind == "valid" {
		if prev.kind == "inaccessible" {
			s.warning, s.blocked = "Settings backup is inaccessible. Saving is paused to protect it.", true
		}
		return pick(current)
	}
	if prev.kind == "valid" {
		if current.kind == "inaccessible" {
			s.warning, s.blocked = "Recovered previous settings. Saving is paused until the original file is accessible.", true
		} else if current.kind == "missing" {
			s.warning = "Recovered previous settings because the current file was missing."
		} else {
			s.warning = "Recovered previous settings. The damaged original will be preserved before saving."
		}
		return pick(prev)
	}
	if current.kind == "missing" && prev.kind == "missing" {
		if _, err := os.Lstat(filepath.Join(dir, "state.tmp")); !errors.Is(err, os.ErrNotExist) {
			s.warning, s.blocked = "An unfinished settings file exists. Saving is paused to protect it.", true
		}
		return defaults, s
	}
	s.warning, s.blocked = "Could not recover settings. Defaults are temporary; saving is paused to protect the original files.", true
	return defaults, s
}

func stateDirectorySync(dir string) error {
	// Windows cannot fsync directory handles via os.File.Sync. Rename on
	// Windows is not guaranteed atomic, but valid backup is written first.
	if runtime.GOOS == "windows" {
		return nil
	}
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func writeStateTemp(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		f.Close()
		if !ok {
			os.Remove(path)
		}
	}()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	ok = true
	return nil
}

// Move suspect bytes into a private, unique subdirectory. Never delete them
// or replace an existing quarantine filename. The unique directory is synced
// before the source directory; recovery remains possible if the final rename
// of the fresh generation later fails.
func quarantineState(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("settings file cannot be safely preserved")
	}
	dir := filepath.Dir(path)
	q, err := os.MkdirTemp(dir, "state-quarantine-")
	if err != nil {
		return err
	}
	dest := filepath.Join(q, filepath.Base(path))
	if err = os.Rename(path, dest); err != nil {
		os.Remove(q)
		return err
	}
	// Do not delete a quarantined file even if chmod / directory sync fails.
	if err = os.Chmod(dest, 0600); err != nil {
		return err
	}
	if err = stateDirectorySync(q); err != nil {
		return err
	}
	return stateDirectorySync(dir)
}

func (s *stateStore) fail(msg string) error {
	return errors.New(msg)
}

func (s *stateStore) save(dir string, value settings) error {
	if dir == "" {
		return nil
	}
	if s.blocked {
		return s.fail("Settings saving is paused to protect previous data.")
	}
	data, err := json.Marshal(value)
	if err != nil || len(data) > maxStateBytes {
		return s.fail("Settings are too large or invalid; previous settings are safe.")
	}
	hash := sha256.Sum256(data)
	if !s.isValidated(hash) {
		_, err = decodeState(data, settings{})
	}
	if err != nil {
		return s.fail("Settings validation failed; previous settings are safe.")
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return s.fail("Could not create private settings directory.")
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return s.fail("Settings directory is not safe to use.")
	}
	currentPath, prevPath := filepath.Join(dir, statePrimary), filepath.Join(dir, statePrevious)
	current, prev := readStateGenerationKnown(currentPath, settings{}, s), readStateGenerationKnown(prevPath, settings{}, s)
	if current.kind == "inaccessible" || prev.kind == "inaccessible" ||
		(current.kind != "valid" && prev.kind != "valid" && (current.kind != "missing" || prev.kind != "missing")) {
		s.blocked = true
		s.warning = "Settings saving is paused to protect unreadable original data."
		return s.fail(s.warning)
	}
	tmp := filepath.Join(dir, "state.tmp")
	if stat, e := os.Lstat(tmp); e == nil {
		if !stat.Mode().IsRegular() || (current.kind != "valid" && prev.kind != "valid") {
			return s.fail("Could not prepare settings write; previous settings are safe.")
		}
		// Stale temp surviving an interrupted save. Preserve rather than
		// remove it: it might contain edits not present in either generation.
		if err := quarantineState(tmp); err != nil {
			return s.fail("Could not preserve unfinished settings.")
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return s.fail("Could not prepare settings write.")
	}
	if current.kind == "valid" && prev.kind == "valid" && bytes.Equal(current.bytes, data) {
		if err := s.invalidateTransport(dir, hash, value.Last); err != nil {
			return s.fail("Could not invalidate previous transport checkpoint.")
		}
		s.remember(current, prev)
		s.bind(hash, value.Last)
		return nil
	}
	if err = writeStateTemp(tmp, data); err != nil {
		return s.fail("Could not write settings; previous settings are safe.")
	}
	defer os.Remove(tmp)
	if current.kind == "valid" {
		// Capture the latest successfully read generation before replacing it.
		backupTmp := filepath.Join(dir, "state.previous.tmp")
		if st, e := os.Lstat(backupTmp); e == nil {
			if !st.Mode().IsRegular() || quarantineState(backupTmp) != nil {
				return s.fail("Could not prepare previous settings backup.")
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			return s.fail("Could not prepare previous settings backup.")
		}
		if err = writeStateTemp(backupTmp, current.bytes); err != nil {
			return s.fail("Could not back up previous settings.")
		}
		defer os.Remove(backupTmp)
		if prev.kind == "corrupt" {
			if err = quarantineState(prevPath); err != nil {
				return s.fail("Could not preserve damaged settings backup.")
			}
			s.warning = "An older damaged settings backup was preserved."
		}
		if err = os.Rename(backupTmp, prevPath); err != nil {
			return s.fail("Could not update previous settings backup.")
		}
		if err = stateDirectorySync(dir); err != nil {
			return s.fail("Could not sync previous settings backup.")
		}
	} else if current.kind == "corrupt" {
		// Only reached with a valid previous generation.
		if err = quarantineState(currentPath); err != nil {
			return s.fail("Could not preserve damaged settings.")
		}
		s.warning = "Recovered settings; the damaged original was preserved."
	}
	// A sidecar may still refer to these exact bytes, including a
	// generation reached again by reverting settings. Invalidate it
	// only after backup preparation succeeds, before committing.
	if err := s.invalidateTransport(dir, hash, value.Last); err != nil {
		return s.fail("Could not invalidate previous transport checkpoint.")
	}
	if err = os.Rename(tmp, currentPath); err != nil {
		return s.fail("Could not replace current settings.")
	}
	// The rename succeeded: update bound generation even if directory
	// sync fails. Any subsequent transport write verifies disk identity.
	backup := prev
	if current.kind == "valid" {
		backup = current
	}
	s.remember(stateGeneration{kind: "valid", hash: hash}, backup)
	s.bind(hash, value.Last)
	if err = stateDirectorySync(dir); err != nil {
		s.warning = "Settings written, but disk synchronization could not be verified."
		// Rename succeeded; reporting a failed transaction would make callers
		// rollback in-memory state even though the new state is on disk.
		return nil
	}
	return nil
}
