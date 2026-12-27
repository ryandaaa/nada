package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

func encodeNadaBackup(b nadaBackup) ([]byte, error) {
	data, e := json.Marshal(b)
	if e != nil {
		return nil, e
	}
	if len(data) > maxBackupBytes {
		return nil, errors.New("Backup exceeds 32 MB.")
	}
	return data, nil
}
func readNadaBackup(path string) (nadaBackup, error) {
	var b nadaBackup
	raw, e := readBackupAsset(path, maxBackupBytes)
	if e != nil {
		return b, e
	}
	if !utf8.Valid(raw) {
		return b, errors.New("Backup must contain valid UTF-8 JSON.")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e = d.Decode(&b); e != nil {
		return b, errors.New("Invalid Nada backup JSON.")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return b, errors.New("Backup contains unexpected trailing data.")
	}
	if e = validateNadaBackup(b); e != nil {
		return b, e
	}
	return b, nil
}

func writeNadaBackup(path string, b nadaBackup) error {
	if err := validateNadaBackup(b); err != nil {
		return err
	}
	if !strings.EqualFold(filepath.Ext(path), ".nadabackup") {
		return errors.New("Choose a filename ending in .nadabackup.")
	}
	if info, e := os.Lstat(path); e == nil && !info.Mode().IsRegular() {
		return errors.New("Backup destination must be a regular file.")
	}
	data, e := encodeNadaBackup(b)
	if e != nil {
		return e
	}
	tmp, e := os.CreateTemp(filepath.Dir(path), ".nada-backup-")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	if _, e = tmp.Write(data); e == nil {
		e = tmp.Sync()
	}
	if closeErr := tmp.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	return os.Rename(tmp.Name(), path)
}
