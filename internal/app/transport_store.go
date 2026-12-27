package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"nada/internal/localfile"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"
)

const transportName = "transport.json"
const maxTransportBytes = 16 << 10

type transportCheckpoint struct {
	Base     string
	Last     string
	Position time.Duration
	Volume   float64
}

func (t transportCheckpoint) valid() bool {
	hash, err := hex.DecodeString(t.Base)
	return err == nil && len(hash) == sha256.Size && len(t.Last) <= maxTransportBytes/2 &&
		utf8.ValidString(t.Last) && t.Position >= 0 && !math.IsNaN(t.Volume) &&
		!math.IsInf(t.Volume, 0) && t.Volume >= 0 && t.Volume <= 1
}

func safeStateFile(path string, maxSize int64) (*os.File, error) {
	// Hold the parent while opening and comparing identities. On Windows
	// Root.Lstat obtains handle-derived file identity rather than a lazy
	// pathname identity. Unix uses nonblocking opens to avoid FIFO races.
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name := filepath.Base(path)
	st, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() < 0 {
		return nil, localfile.ErrNotRegular
	}
	if st.Size() > maxSize {
		return nil, localfile.ErrTooLarge
	}
	f, err := localfile.OpenBoundedRegularFile(root, name)
	if err != nil {
		return nil, err
	}
	actual, err := f.Stat()
	current, currentErr := root.Lstat(name)
	if err != nil || currentErr != nil || !localfile.SameTrackFile(st, actual) || !localfile.SameTrackFile(actual, current) || !actual.Mode().IsRegular() {
		f.Close()
		return nil, localfile.ErrChanged
	}
	if actual.Size() > maxSize {
		f.Close()
		return nil, localfile.ErrTooLarge
	}
	return f, nil
}

func readTransport(path string) (transportCheckpoint, error) {
	var t transportCheckpoint
	f, err := safeStateFile(path, maxTransportBytes)
	if err != nil {
		return t, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxTransportBytes+1))
	if err != nil || len(b) == 0 || len(b) > maxTransportBytes || !utf8.Valid(b) {
		return t, errors.New("invalid transport checkpoint")
	}
	b = bytes.TrimSpace(b)
	if len(b) == 0 || b[0] != '{' {
		return t, errors.New("invalid transport checkpoint")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := stateJSONValue(d, 0); err != nil {
		return t, err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return t, errors.New("trailing transport data")
	}
	// Require all four fields, including zero Position/Volume. Unknown
	// and case-insensitive duplicate fields are rejected.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil || len(raw) != 4 {
		return t, errors.New("invalid transport fields")
	}
	for _, k := range []string{"Base", "Last", "Position", "Volume"} {
		v, ok := raw[k]
		if !ok || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return t, errors.New("missing transport fields")
		}
	}
	d = json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&t); err != nil {
		return t, err
	}
	if !t.valid() {
		return t, errors.New("invalid transport checkpoint")
	}
	return t, nil
}

func (s *stateStore) transportReady(last string) bool {
	return !s.blocked && s.baseKnown && s.baseLast == last && s.known[0] && s.validated[0] == s.baseHash
}

func (s *stateStore) applyTransport(dir string, v settings) settings {
	if !s.baseKnown || s.baseLast != v.Last {
		return v
	}
	t, err := readTransport(filepath.Join(dir, transportName))
	base, _ := s.fingerprint()
	if err == nil && t.Base == base && t.Last == v.Last {
		v.Position, v.Volume = t.Position, t.Volume
	}
	return v
}

func stateFileFingerprint(path string) ([sha256.Size]byte, error) {
	var hash [sha256.Size]byte
	f, err := safeStateFile(path, maxStateBytes)
	if err != nil {
		return hash, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxStateBytes+1))
	if err != nil || n == 0 || n > maxStateBytes {
		return hash, errors.New("invalid state fingerprint")
	}
	copy(hash[:], h.Sum(nil))
	return hash, nil
}

// Prevent a formerly matching checkpoint overriding an explicit full save
// when identical generation bytes recur. Unrelated/corrupt/nonregular
// sidecars are ignored rather than followed or removed.
func (s *stateStore) invalidateTransport(dir string, hash [sha256.Size]byte, last string) error {
	path := filepath.Join(dir, transportName)
	t, err := readTransport(path)
	if err != nil || t.Base != hex.EncodeToString(hash[:]) || t.Last != last {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return stateDirectorySync(dir)
}

// saveTransport is the bounded periodic checkpoint. It cannot overwrite
// the full state or backup, and never accepts a different track identity.
// Rehash the actual primary bytes without a full JSON allocation/parse;
// a different generation is stale, and the full-save path validates it.
func (s *stateStore) saveTransport(dir, last string, pos time.Duration, volume float64) error {
	if dir == "" {
		return nil
	}
	if !s.transportReady(last) {
		return errors.New("Transport checkpoint needs a saved settings generation.")
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() {
		return errors.New("Settings directory is not safe to use.")
	}
	hash, err := stateFileFingerprint(filepath.Join(dir, statePrimary))
	if err != nil || hash != s.baseHash {
		return errors.New("Settings generation changed; transport checkpoint skipped.")
	}
	base, _ := s.fingerprint()
	t := transportCheckpoint{base, last, pos, volume}
	if !t.valid() {
		return errors.New("Invalid transport checkpoint.")
	}
	data, err := json.Marshal(t)
	if err != nil || len(data) > maxTransportBytes {
		return errors.New("Invalid transport checkpoint.")
	}
	target := filepath.Join(dir, transportName)
	if info, e := os.Lstat(target); e == nil && !info.Mode().IsRegular() || e != nil && !errors.Is(e, os.ErrNotExist) {
		return errors.New("Transport checkpoint path is unsafe.")
	}
	f, err := os.CreateTemp(dir, "transport-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	// Recheck target before rename without ever following a symlink.
	if info, e := os.Lstat(target); e == nil && !info.Mode().IsRegular() || e != nil && !errors.Is(e, os.ErrNotExist) {
		return errors.New("Transport checkpoint path is unsafe.")
	}
	if err = os.Rename(tmp, target); err != nil {
		return err
	}
	return stateDirectorySync(dir)
}
