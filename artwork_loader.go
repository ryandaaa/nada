package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type artworkJob struct {
	role, key, path, dir string
	generation           uint64
	override             metadataOverride
}
type artworkLoader struct {
	artworkKey                      string
	artGeneration, detailGeneration uint64
	artworkBusy                     bool
	pendingCurrent, pendingDetail   *artworkJob
}

func decodeArtworkJob(job artworkJob) (ui.ImageSource, ui.Color) {
	scratch := app{dir: job.dir, settings: settings{MetadataOverrides: map[string]metadataOverride{job.key: job.override}}}
	if art, tint := scratch.metadataArt(job.key); art != nil {
		return art, tint
	}
	art := scratch.albumArt(job.path)
	return art, scratch.tint
}
func (a *app) queueArtwork(role, key, path string) {
	if a.libraryRootUnavailable(key) {
		path = ""
	}
	var gen uint64
	if role == "current" {
		a.artGeneration++
		gen = a.artGeneration
	} else {
		a.detailGeneration++
		gen = a.detailGeneration
	}
	job := artworkJob{role: role, key: key, path: path, dir: a.dir, generation: gen, override: a.MetadataOverrides[key]}
	// Native test rendering has no event loop. The same decode and acceptance
	// functions run synchronously for a deterministic fixture.
	if a.win == nil {
		art, tint := decodeArtworkJob(job)
		a.acceptArtwork(job, art, tint)
		return
	}
	if role == "current" {
		a.pendingCurrent = &job
	} else {
		a.pendingDetail = &job
	}
	a.nextArtworkJob()
}
func (a *app) nextArtworkJob() {
	if a.artworkBusy {
		return
	}
	job := a.pendingCurrent
	if job != nil {
		a.pendingCurrent = nil
	} else {
		job = a.pendingDetail
		a.pendingDetail = nil
	}
	if job == nil {
		return
	}
	if a.libraryRootUnavailable(job.key) {
		job.path = ""
	}
	a.artworkBusy = true
	go func(j artworkJob) {
		art, tint := decodeArtworkJob(j)
		mygo.RunOnMain(func() { a.artworkBusy = false; a.acceptArtwork(j, art, tint); a.nextArtworkJob() })
	}(*job)
}
func (a *app) acceptArtwork(job artworkJob, art ui.ImageSource, tint ui.Color) {
	if job.path != "" && a.libraryRootUnavailable(job.key) {
		return
	}
	if job.role == "current" {
		if job.key != a.Last || job.generation != a.artGeneration {
			return
		}
		a.artwork, a.tint = art, tint
		if a.detailKey == a.Last {
			a.detailArt = art
			if art == nil {
				a.detailArt = a.sleeve(a.songs[a.Last], false)
			}
		}
		if a.immersive && a.sceneKey == a.Last && (a.scene == nil || a.sceneFallback) {
			a.scene = art
			a.sceneFallback = false
		}
	} else {
		if job.key != a.detailKey || job.generation != a.detailGeneration {
			return
		}
		if art != nil {
			a.detailArt = art
		} else {
			a.detailArt = a.sleeve(a.songs[job.key], false)
		}
	}
	a.refresh()
}
