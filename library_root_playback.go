package main

import (
	"errors"
	"os"
	"strings"

	"github.com/egoist/mygo/audio"
)

var errPlaybackRootChanged = errors.New("Music folder changed or is unavailable. Reconnect the original or refresh before playing.")

// Immutable strings only: safe to copy into a prefetch worker without
// sharing app state, or keeping a lazy OS FileInfo from a previous poll.
type libraryPlaybackRootTicket struct {
	root, resolved, signature string
}

func (a *app) libraryPlaybackTicket(key string) (libraryPlaybackRootTicket, error) {
	if key == "" || strings.HasPrefix(key, "tg:") {
		return libraryPlaybackRootTicket{}, nil
	}
	for _, status := range a.libraryRootStatuses {
		if !withinRoot(status.Root, key) {
			continue
		}
		if !status.Available {
			return libraryPlaybackRootTicket{}, errPlaybackRootChanged
		}
		// Statuses from actual completed scans carry the resolved path. Tests
		// and legacy/direct metadata-only callers may not have a fingerprint.
		if status.TrustedResolved == "" {
			return libraryPlaybackRootTicket{}, nil
		}
		return libraryPlaybackRootTicket{
			root:      status.Root,
			resolved:  status.TrustedResolved,
			signature: status.TrustedSignature,
		}, nil
	}
	// Explicit loose files outside watched folders and account cache paths
	// use the regular decoder's file checks, not a library-volume ticket.
	return libraryPlaybackRootTicket{}, nil
}

func (ticket libraryPlaybackRootTicket) verify() error {
	if ticket.root == "" {
		return nil
	}
	current, err := currentLibraryRootIdentity(ticket.root)
	if err != nil || !sameLogicalRoot(ticket.resolved, current.resolved) ||
		ticket.signature != "" && current.signature != ticket.signature {
		return errPlaybackRootChanged
	}
	// If no physical signature was available from the filesystem at scan
	// time, resolved-location matching still detects alias retargets. It
	// cannot distinguish replacement of the same ordinary directory.
	return nil
}

// Ordinary playback and asynchronous crossfade share the same checks before
// and after decoder creation. In the normal unmount/retarget-before-poll case,
// the replacement's decoder is never opened. Checks around a path-based
// decoder are not an adversarial proof against swap-away-and-back in between;
// a stronger design would anchor decoder opens to a retained directory handle.
func openRootCheckedPlayer(ticket libraryPlaybackRootTicket, path string, ctl *equalizerControl, spec *spectrumControl, source *os.FileInfo) (*audio.Player, *spectrumTap, error) {
	if source != nil {
		*source = nil
	}
	if err := ticket.verify(); err != nil {
		return nil, nil, err
	}
	p, tap, err := openEQPlayerWithSpectrum(path, ctl, spec, source)
	if err != nil {
		return nil, nil, err
	}
	if err := ticket.verify(); err != nil {
		if p != nil {
			p.Close()
		}
		if source != nil {
			*source = nil
		}
		return nil, nil, err
	}
	return p, tap, nil
}

func openRootCheckedGaplessInput(ticket libraryPlaybackRootTicket, path string) (gaplessInput, error) {
	if err := ticket.verify(); err != nil {
		return gaplessInput{}, err
	}
	in, err := openGaplessInput(path)
	if err != nil {
		return gaplessInput{}, err
	}
	if err := ticket.verify(); err != nil {
		in.close()
		return gaplessInput{}, err
	}
	return in, nil
}

// Called only at prefetch acceptance, first audible overlap, and promotion.
// fadeMatches runs every tick and never touches the filesystem.
func (a *app) fadeRootStillValid() bool {
	ticket, err := a.libraryPlaybackTicket(a.fadeKey)
	return err == nil && ticket == a.fadeRootTicket && ticket.verify() == nil
}
