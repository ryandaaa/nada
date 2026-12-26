package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func healthFixture(t *testing.T, root, name, contents string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func TestLibraryHealthExact25(t *testing.T) {
	root := t.TempDir()
	a := healthFixture(t, root, "a.wav", "silent-fixture")
	b := healthFixture(t, root, "nested/b.wav", "silent-fixture")
	c := healthFixture(t, root, "c.wav", "other--fixture")
	d := healthFixture(t, root, "d.wav", "longer fixture payload")
	e := healthFixture(t, root, "e.wav", "short")
	tracks := map[string]track{
		a:            {Title: "Test", Artist: "Fictional"},
		b:            {Title: "test", Artist: "fictional"},
		c:            {Title: "Other", Artist: "Another"},
		d:            {Title: " Test ", Artist: " Fictional "},
		e:            {Title: "Unrelated", Artist: "Fictional"},
		"tg:123:456": {Title: "Ignored"},
	}
	result, err := scanLibraryHealth(context.Background(), root, tracks, healthScanLimits{})
	if err != nil || result.Scanned != 5 || len(result.Exact) != 1 || !slices.Equal(result.Exact[0].Paths, []string{a, b}) || result.Exact[0].DistinctFiles != 2 || len(result.Possible) != 1 || !slices.Equal(result.Possible[0].Paths, []string{a, d, b}) {
		t.Fatalf("report %+v err=%v", result, err)
	}
	if result.HashedBytes != 3*int64(len("silent-fixture")) {
		t.Fatalf("unique-size files hashed: %+v", result)
	}
}
func TestLibraryHealthLimits25(t *testing.T) {
	root := t.TempDir()
	a := healthFixture(t, root, "a.wav", "aaaa")
	b := healthFixture(t, root, "b.wav", "aaaa")
	c := healthFixture(t, root, "c.wav", "bbbb")
	tracks := map[string]track{a: {}, b: {}, c: {}}
	result, err := scanLibraryHealth(context.Background(), root, tracks, healthScanLimits{MaxHashBytes: 8})
	if err != nil || !result.Partial || result.HashedBytes != 8 || result.Skipped != 1 || len(result.Exact) != 1 {
		t.Fatalf("budget %+v %v", result, err)
	}
	result, err = scanLibraryHealth(context.Background(), root, tracks, healthScanLimits{MaxFileBytes: 3})
	if err != nil || !result.Partial || result.HashedBytes != 0 || result.Skipped != 3 || len(result.Exact) != 0 {
		t.Fatalf("cap %+v %v", result, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = scanLibraryHealth(ctx, root, tracks, healthScanLimits{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel %v", err)
	}
}
func TestLibraryHealthPaths25(t *testing.T) {
	root := t.TempDir()
	a := healthFixture(t, root, "a.wav", "data")
	missing := filepath.Join(root, "missing.wav")
	linked := filepath.Join(root, "linked.wav")
	if err := os.Symlink(a, linked); err != nil {
		t.Skip(err)
	}
	outside := t.TempDir()
	ext := healthFixture(t, outside, "ext.wav", "data")
	aliasDir := filepath.Join(root, "alias")
	if err := os.Symlink(outside, aliasDir); err != nil {
		t.Skip(err)
	}
	hard := filepath.Join(root, "hard.wav")
	if err := os.Link(a, hard); err != nil {
		t.Skip(err)
	}
	result, err := scanLibraryHealth(context.Background(), root, map[string]track{a: {}, missing: {}, linked: {}, filepath.Join(aliasDir, "ext.wav"): {}, hard: {}, ext: {}}, healthScanLimits{})
	if err != nil || len(result.Exact) != 1 || len(result.Exact[0].Paths) != 3 || result.Exact[0].DistinctFiles != 2 || result.Missing != 1 || result.Unreadable != 1 || result.Skipped != 1 {
		t.Fatalf("links %+v err=%v", result, err)
	}
}
func TestLibraryHealthUnstable25(t *testing.T) {
	root := t.TempDir()
	path := healthFixture(t, root, "a.wav", "old")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("new contents"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := healthHash(context.Background(), nil, healthCandidate{path: path, info: info}, make([]byte, 2)); !errors.Is(err, errHealthUnstable) {
		t.Fatalf("changed accepted: %v", err)
	}
}

func TestLibraryHealthMultipleRoots33(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	a := healthFixture(t, first, "a.wav", "data")
	b := healthFixture(t, second, "b.wav", "data")
	missingRoot := filepath.Join(t.TempDir(), "missing")
	missing := filepath.Join(missingRoot, "missing.wav")
	// A nested symlink in any additional root is rejected even if it points
	// into another configured root with a valid indexed audio file.
	alias := filepath.Join(second, "alias")
	linked := ""
	if e := os.Symlink(first, alias); e == nil {
		linked = filepath.Join(alias, "a.wav")
	}
	tracks := map[string]track{a: {}, b: {}, missing: {}}
	if linked != "" {
		tracks[linked] = track{}
	}
	report, e := scanLibraryHealthRoots(context.Background(), []string{first, second, missingRoot}, tracks, healthScanLimits{})
	if e != nil || report.Scanned != 2 || report.UnavailableRoots != 1 || report.Missing != 1 || !report.Partial || len(report.Exact) != 1 || len(report.Exact[0].Paths) != 2 || report.Exact[0].DistinctFiles != 2 {
		t.Fatal("multiroot health", report, e)
	}
	if linked != "" && report.Unreadable != 1 {
		t.Fatal("additional root nested symlink followed", report)
	}
}

func TestLibraryHealthUnavailableStatusAndAlias33(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	a := healthFixture(t, first, "a.wav", "data")
	b := healthFixture(t, second, "b.wav", "data")
	report, e := scanLibraryHealthRootSnapshot(context.Background(), []string{first, second}, map[string]bool{second: true}, map[string]track{a: {}, b: {}}, healthScanLimits{})
	if e != nil || report.Scanned != 1 || report.UnavailableRoots != 1 || report.Unreadable != 1 || len(report.Exact) != 0 || !report.Partial {
		t.Fatal("blocked watcher root read", report, e)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if e = os.Symlink(first, alias); e != nil {
		t.Skip("symlink unavailable")
	}
	report, e = scanLibraryHealthRoots(context.Background(), []string{first, alias}, map[string]track{a: {}, filepath.Join(alias, "a.wav"): {}}, healthScanLimits{})
	if e != nil || report.Scanned != 1 || report.UnavailableRoots != 1 || len(report.Exact) != 0 || !report.Partial {
		t.Fatal("duplicate root alias scanned", report, e)
	}
}
