package testutil

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func MakeSilentCodec(t *testing.T, format, codec string, extra ...string) string {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	path := filepath.Join(t.TempDir(), "silence."+format)
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo", "-t", "0.25", "-c:a", codec}
	args = append(args, extra...)
	args = append(args, path)
	if out, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
		t.Skipf("fixture encoder unavailable: %v (%s)", err, out)
	}
	return path
}
