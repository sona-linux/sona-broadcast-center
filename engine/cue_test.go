package main

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// taped records a short show: a song, a talk break and another song. It gives
// the file, and where each song began in it, from the sound itself.
func (r *rig) taped(dir, kind string) (path string, one, two float64) {
	r.t.Helper()
	r.s.set.RecordFolder, r.s.set.RecordAs = dir, kind
	src := r.t.TempDir()
	r.must(request{Do: "add", Paths: []string{song(r.t, src, "one", 3, 0.1, 0), "", song(r.t, src, "two", 60, 0.3, 0)}})
	r.must(request{Do: "record", On: true})
	path = r.s.recorder.path
	from := len(r.program)
	r.play(1.3)
	r.must(request{Do: "next"})
	r.play(5)
	r.must(request{Do: "next"})
	r.play(4)
	r.must(request{Do: "record"})
	if n := r.said("recorded"); len(n) != 1 || n[0].Count != 4 {
		r.t.Error(n)
	}
	first := func(level float64) float64 {
		i := slices.IndexFunc(r.program[from:], func(x float32) bool { return near(float64(x), level) })
		return float64(i) / Rate
	}
	one, two = first(0.1), first(0.3)
	r.must(request{Do: "stop", Now: true})
	r.must(request{Do: "clear"})
	r.play(0.1)
	return path, one, two
}

// Every song in the cue sheet starts where the recording has it.
func TestACueSheet(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	path, one, two := r.taped(dir, "flac")
	c, err := readCue(cueOf(path))
	if err != nil || c.File != filepath.Base(path) || len(c.Marks) != 4 {
		t.Fatal(c, err)
	}
	want := []Mark{{0, fileTitle(path), ""}, {one, "one", ""}, {one + 3, talkTitle, ""}, {two, "two", ""}}
	for i, m := range c.Marks {
		by := 1.0 / cueFrames
		if m.Title == talkTitle {
			by = 0.1 // That is when it was noticed.
		}
		if m.Title != want[i].Title || math.Abs(m.At-want[i].At) > by {
			t.Errorf("%v, not %v", m, want[i])
		}
	}
}

// The song that plays when a recording begins is the first one.
func TestACueSheetFromTheMiddle(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.s.set.RecordFolder = dir
	r.add(song(t, dir, "one", 30, 0.1, 0))
	r.must(request{Do: "next"})
	r.play(5)
	r.must(request{Do: "record", On: true})
	path := r.s.recorder.path
	r.play(1)
	// It is there before the end, for a crash.
	if c, err := readCue(cueOf(path)); err != nil || len(c.Marks) != 1 || c.Marks[0] != (Mark{0, "one", ""}) {
		t.Error(c, err)
	}
	r.must(request{Do: "record"})
}

func TestReadingCueSheets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.cue")
	back := CueSheet{ID: "ab", File: "Café.mp3", Marks: []Mark{{0, `Say 'yes'`, "Ä & B"}, {3725.04, "Long", ""}}}
	os.WriteFile(path, back.text(), 0o644)
	if c, err := readCue(path); err != nil || c.ID != "ab" || c.File != back.File || len(c.Marks) != 2 ||
		c.Marks[0] != back.Marks[0] || !near(c.Marks[1].At, 3725.04) {
		t.Error(c, err)
	}
	// Of another program, on an old Windows.
	os.WriteFile(path, []byte("PERFORMER \"All\"\r\nFILE \"C:\\Music\\a b.wav\" WAVE\r\n  TRACK 01 AUDIO\r\n    TITLE \"Caf\xe9\"\r\n"+
		"    INDEX 00 00:00:00\r\n    INDEX 01 00:02:00\r\n"), 0o644)
	if c, err := readCue(path); err != nil || baseOf(c.File) != "a b.wav" || len(c.Marks) != 1 ||
		c.Marks[0] != (Mark{2, "Café", ""}) {
		t.Error(c, err)
	}
	os.WriteFile(path, []byte("nothing of the kind"), 0o644)
	if c, err := readCue(path); err == nil {
		t.Error(c)
	}
}

func move(t *testing.T, from, to string) string {
	t.Helper()
	os.MkdirAll(filepath.Dir(to), 0o755)
	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
	return to
}

// A recording and its cue sheet find each other when one of them was moved or
// has another name.
func TestMovedRecordings(t *testing.T) {
	for _, kind := range []string{"flac", "mp3-192"} {
		t.Run(kind, func(t *testing.T) {
			r, dir, away := newRig(t), t.TempDir(), t.TempDir()
			path, _, _ := r.taped(dir, kind)
			ending := filepath.Ext(path)
			lib := r.s.library()
			finds := func(l Library, path, what string) {
				t.Helper()
				p, err := Probe(path)
				if err != nil || p.Recording == "" {
					t.Fatal(what, p, err)
				}
				if c := l.cueFor(p); c == nil || c.ID != p.Recording {
					t.Errorf("%s: no cue sheet", what)
				}
			}
			finds(lib, path, "beside it")
			cue := cueOf(path)
			path = move(t, path, filepath.Join(away, "sub", "my show"+ending))
			finds(lib, path, "the recording was moved and renamed")
			// From the cue sheet to the recording, with only its number to go by.
			looking := Library{index: lib.index, folders: []string{away}}
			if in, err := looking.playlist(cue); err != nil || len(in) != 1 || in[0].Path != path {
				t.Errorf("%v %v, not %s", in, err, path)
			}
			cue = move(t, cue, filepath.Join(dir, "sheets", "other.cue"))
			finds(lib, path, "both were moved")
			move(t, cue, filepath.Join(away, "sub", "third.cue"))
			finds(Library{index: lib.index}, path, "under another name beside it")

			// The cue sheet of another recording is not taken for its own.
			os.Remove(filepath.Join(away, "sub", "third.cue"))
			wrong := CueSheet{ID: "other", File: filepath.Base(path), Marks: []Mark{{0, "wrong", ""}}}
			os.WriteFile(cueOf(path), wrong.text(), 0o644)
			p, _ := Probe(path)
			if c := (Library{index: lib.index, folders: []string{away}}).cueFor(p); c != nil {
				t.Error(c)
			}
		})
	}
}

// The titles are said while a recording plays, and while it is listened to.
func TestPlayingARecording(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	path, one, _ := r.taped(dir, "flac")
	path = move(t, path, filepath.Join(t.TempDir(), "moved.flac"))
	r.must(request{Do: "add", Paths: []string{path}})
	r.must(request{Do: "next"})
	r.said("")
	r.play(one + 0.3)
	if a := r.s.airNow(); a["part"].(*Mark).Title != "one" {
		t.Error(a)
	}
	r.play(7.5)
	var heard []string
	for _, n := range r.said("part") {
		heard = append(heard, n.Track.Title)
	}
	if !slices.Equal(heard[max(len(heard)-3, 0):], []string{"one", talkTitle, "two"}) {
		t.Error(heard)
	}
	r.must(request{Do: "stop", Now: true})
	r.must(request{Do: "listen", Line: r.s.lines[0].ID, From: one + 1})
	r.said("")
	r.play(0.5)
	if n := r.said("part"); len(n) != 1 || n[0].Track.Title != "one" {
		t.Error(n)
	}
	r.must(request{Do: "listen-by", By: -one - 1})
	r.play(0.5)
	if a := r.s.airNow()["listening"].(reply); a["part"].(*Mark).Title == "one" {
		t.Error(a)
	}
	r.must(request{Do: "listen-stop"})
	// The recording and its cue sheet chosen together are one line.
	r.must(request{Do: "clear"})
	cue := CueSheet{ID: "", File: "moved.flac", Marks: []Mark{{0, "x", ""}}}
	os.WriteFile(cueOf(path), cue.text(), 0o644)
	if a := r.must(request{Do: "add", Paths: []string{path, cueOf(path)}}); a["added"] != 1.0 {
		t.Error(a)
	}
	// Without its cue sheet that is said, and it plays all the same.
	files, _ := filepath.Glob(filepath.Join(dir, "*.cue"))
	for _, f := range files {
		os.Remove(f)
	}
	r.must(request{Do: "next"})
	r.play(0.2)
	if len(r.said("no-cue")) != 1 || r.s.cur == nil {
		t.Error("nobody said that the cue sheet is gone")
	}
}

// Before its first song a recording has only its own name, which is said once.
func TestARecordingWithNoSongYet(t *testing.T) {
	r := newRig(t)
	path := song(t, t.TempDir(), "Show", 3, 0.1, 0)
	cue := CueSheet{File: filepath.Base(path), Marks: []Mark{{0, "Show", ""}, {1, "one", "A"}}}
	os.WriteFile(cueOf(path), cue.text(), 0o644)
	r.must(request{Do: "add", Paths: []string{path}})
	r.must(request{Do: "next"})
	r.play(2)
	if n := r.said("part"); len(n) != 1 || n[0].Track.Title != "one" {
		t.Error(n)
	}
}

func TestSearchingInALink(t *testing.T) {
	dir := t.TempDir()
	real, link := filepath.Join(dir, "real"), filepath.Join(dir, "link")
	os.Mkdir(real, 0o755)
	os.WriteFile(filepath.Join(real, "1.cue"), nil, 0o644)
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if got := search(link, func(p string) bool { return filepath.Ext(p) == ".cue" }); got != filepath.Join(link, "1.cue") {
		t.Error(got)
	}
}
