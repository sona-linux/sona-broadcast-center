package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// here adds a place where a recording starts.
func (r *rig) here(name, folder string, before int64) int64 {
	r.t.Helper()
	b, _ := json.Marshal(RecordHere{Name: name, Folder: folder})
	return int64(r.must(request{Do: "record-here", Settings: b, Before: before})["first"].(float64))
}

func areThere(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, n := range names {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Error(err)
		}
	}
}

// The recording starts before the first song, has all of it, and has the name
// and the folder that were chosen, and its cue sheet too.
func TestARecordingStartsWithAPlaylist(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.s.set.RecordAs = "flac"
	to := filepath.Join(dir, "my shows")
	r.add(song(t, dir, "one", 3, 0.1, 0), song(t, dir, "two", 3, 0.3, 0))
	r.here("Friday show", to, r.line("one"))
	r.order(">Start recording: Friday show one two")
	r.must(request{Do: "next"})
	r.order("Start recording: Friday show *one >two")
	if n := r.said("recording"); len(n) != 1 || n[0].File != filepath.Join(to, "Friday show.flac") || n[0].Why != "place" {
		t.Fatal(n)
	}
	r.play(7)
	r.must(request{Do: "record"})
	r.play(0.5)
	areThere(t, to, "Friday show.flac", "Friday show.cue")
	all := left(t, filepath.Join(to, "Friday show.flac"))
	if len(all) < 6*Rate || !near(float64(all[Rate/5]), 0.1) || !near(float64(all[4*Rate]), 0.3) {
		t.Error("the songs are not in the recording", len(all))
	}
	sheet, err := readCue(filepath.Join(to, "Friday show.cue"))
	if err != nil || len(sheet.Marks) != 2 || sheet.Marks[0].Title != "one" || sheet.Marks[0].At != 0 || sheet.Marks[1].Title != "two" {
		t.Error(sheet, err)
	}
}

// Between two songs: the first ends completely, and the recording has nothing
// of it. The show goes on by itself.
func TestARecordingStartsBetweenSongs(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.s.set.RecordAs, r.s.set.RecordFolder, r.s.set.Overlap = "flac", dir, 2
	r.add(song(t, dir, "one", 4, 0.1, 0), song(t, dir, "two", 4, 0.3, 0))
	r.here("Second", "", r.line("two"))
	r.order(">one Start recording: Second two")
	r.must(request{Do: "next"})
	r.play(3.5)
	if r.s.recorder != nil || len(r.s.mix.sinks) != 0 {
		t.Fatal("it records too early")
	}
	r.play(2)
	r.order("one Start recording: Second *two >")
	r.must(request{Do: "record"})
	r.play(0.5)
	for i, x := range left(t, filepath.Join(dir, "Second.flac")) {
		if x != 0 && !near(float64(x), 0.3) {
			t.Fatalf("frame %d is %f", i, x)
		}
	}
}

// What the person does around a place where a recording starts.
func TestPlacesAndThePerson(t *testing.T) {
	dir := t.TempDir()
	one, two := song(t, dir, "one", 30, 0.1, 0), song(t, dir, "two", 30, 0.3, 0)
	for _, c := range []struct {
		name  string
		lines []string
		do    func(r *rig)
		want  string
		begun int
	}{
		{"a break behind it is taken, and recorded", []string{"*", "", one}, nil, "Start recording: x Talk break >one", 1},
		{"a break before it is over", []string{"", "*", one}, nil, "Talk break Start recording: x *one >", 1},
		{"only a break to record", []string{"*", ""}, nil, "Start recording: x Talk break >", 1},
		{"a song further down", []string{"*", one, two}, func(r *rig) { r.must(request{Do: "play", Line: r.line("two")}) },
			"Start recording: x one *two >", 1},
		{"a song above it", []string{one, "*", two}, func(r *rig) { r.must(request{Do: "play", Line: r.line("one")}) },
			"*one >Start recording: x two", 0},
		{"a missing song behind it", []string{"*", filepath.Join(dir, "gone.wav"), two}, nil, "", 1},
		{"nothing behind it", []string{"*"}, func(r *rig) {
			if a := r.ask(request{Do: "next"}); a["why"] != "end" {
				t.Error(a)
			}
		}, ">Start recording: x", 0},
		{"a break, and nothing behind it", []string{"", "*"}, func(r *rig) {
			if a := r.ask(request{Do: "next"}); a["why"] != "end" {
				t.Error(a)
			}
		}, ">Talk break Start recording: x", 0},
		{"it can't be played or heard", []string{"*", one}, func(r *rig) {
			for _, do := range []string{"play", "listen"} {
				if a := r.ask(request{Do: do, Line: r.line("Start recording: x")}); a["why"] != "record-here" {
					t.Error(a)
				}
			}
		}, ">Start recording: x one", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.s.set.RecordFolder = t.TempDir()
			for _, p := range c.lines {
				if p == "*" {
					p = newPlace(RecordHere{Name: "x"}).Path
				}
				if strings.Contains(p, "gone") {
					r.s.lines = append(r.s.lines, &Line{ID: r.s.newID(), Track: Track{Path: p, Title: "gone"}})
					continue
				}
				r.must(request{Do: "add", Paths: []string{p}, After: lastLine(r)})
			}
			if c.do == nil {
				r.must(request{Do: "next"})
			} else {
				c.do(r)
			}
			r.play(0.5)
			if c.want != "" {
				r.order(c.want)
			} else {
				r.order("Start recording: x gone *two >")
			}
			if n := r.said("recording"); len(n) != c.begun {
				t.Error(n)
			}
		})
	}
}

func lastLine(r *rig) int64 {
	if n := len(r.s.lines); n > 0 {
		return r.s.lines[n-1].ID
	}
	return 0
}

// After the song before it the recording stops, also when nothing follows, and
// when each song is started by hand.
func TestARecordingStops(t *testing.T) {
	dir := t.TempDir()
	one, two := song(t, dir, "one", 3, 0.1, 0), song(t, dir, "two", 3, 0.3, 0)
	start, stop := newPlace(RecordHere{Name: "x"}).Path, stopMark
	for _, c := range []struct {
		name  string
		lines []string
		hand  bool
		want  string
		secs  float64
	}{
		{"between songs", []string{start, one, stop, two}, false, "Start recording: x one Stop recording *two >", 3},
		{"at the end", []string{start, one, stop}, false, "Start recording: x one Stop recording >", 3},
		{"by hand", []string{start, one, stop, two}, true, "Start recording: x one Stop recording >two", 3},
		{"stop and start", []string{start, one, stop, start, two}, false, "Start recording: x one Stop recording Start recording: x *two >", 3},
		{"a missing song before it", []string{start, one, "gone", stop}, false, "Start recording: x one gone Stop recording >", 3},
		{"nothing to stop", []string{one, stop, two}, false, "one Stop recording *two >", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.s.set.RecordFolder, r.s.automatic = t.TempDir(), !c.hand
			for _, p := range c.lines {
				if p == "gone" {
					r.s.lines = append(r.s.lines, &Line{ID: r.s.newID(), Track: Track{Path: "/gone.wav", Title: "gone"}})
					continue
				}
				r.must(request{Do: "add", Paths: []string{p}, After: lastLine(r)})
			}
			r.must(request{Do: "next"})
			r.play(5)
			r.order(c.want)
			n := r.said("recorded")
			if c.secs == 0 && len(n) != 0 || c.secs != 0 && (len(n) != 1 || n[0].Seconds < c.secs-0.1 || n[0].Seconds > c.secs+0.5) {
				t.Error(n)
			}
		})
	}
}

// A talk break at the end is recorded until the person is done.
func TestARecordingStopsAfterTalking(t *testing.T) {
	r := newRig(t)
	r.s.set.RecordFolder = t.TempDir()
	r.must(request{Do: "add", Paths: []string{newPlace(RecordHere{Name: "x"}).Path, "", stopMark}})
	r.must(request{Do: "next"})
	r.play(2)
	if r.s.recorder == nil {
		t.Fatal("the talk break is not recorded")
	}
	r.must(request{Do: "next"})
	if r.s.recorder != nil {
		t.Fatal("it is still recorded")
	}
	if a := r.ask(request{Do: "next"}); a["why"] != "end" {
		t.Error(a)
	}
	r.play(0.2)
}

func TestStopPlacesAreKept(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.add(song(t, dir, "one", 3, 0.1, 0), song(t, dir, "two", 3, 0.1, 0))
	r.must(request{Do: "record-here", Settings: []byte(`{"stop": true}`), After: r.line("one")})
	r.order(">one Stop recording two")
	list := filepath.Join(dir, "list.m3u8")
	r.must(request{Do: "save", Path: list})
	r.must(request{Do: "open", Path: list, Replace: true})
	r.order(">one Stop recording two")
	for _, do := range []string{"play", "listen"} {
		if a := r.ask(request{Do: do, Line: r.line("Stop recording")}); a["why"] != "record-stops-here" {
			t.Error(a)
		}
	}
	if a := r.ask(request{Do: "record-here", Line: r.line("Stop recording"), Settings: []byte(`{"name": "x"}`)}); a["ok"] != false {
		t.Error(a)
	}
	place := newPlace(RecordHere{Name: "x"}).Path
	a := song(t, dir, "a", 3, 0.1, 0)
	os.WriteFile(list, []byte(stopMark+"\n"+a+"\n"+place+"\n"), 0o644)
	if got := names((&Entry{Paths: []string{list}, Take: takeAll, Mix: true}).choose(Library{})); got != "Start recording: x a Stop recording" {
		t.Error(got)
	}
}

// The next hour comes before the playlist is over: the recording stops all the
// same, after the song that is playing.
func TestARecordingOfAnHourStops(t *testing.T) {
	r, dir := newRig(t), t.TempDir() // It is 8 PM.
	r.s.set.RecordFolder = filepath.Join(dir, "recorded")
	longSongs(t, filepath.Join(dir, "A"), 1000, "one", "two", "three", "four", "five")
	r.plan(Entry{Name: "R", Take: takeHours, Paths: []string{filepath.Join(dir, "A")}})
	r.play(1)
	nine, _ := filepath.Glob(filepath.Join(r.s.playlistFolder, "*", "*December 26th, 2026 9*PM.m3u8"))
	if len(nine) != 1 {
		t.Fatal(playlists(t, r))
	}
	b, _ := os.ReadFile(nine[0])
	os.WriteFile(nine[0], []byte(newPlace(RecordHere{Name: "Nine"}).Path+"\n"+string(b)+stopMark+"\n"), 0o644)
	r.nextHour()
	if r.s.recorder == nil {
		t.Fatal("it is not recorded", r.titles())
	}
	r.nextHour()
	if l := r.s.upNext(); l == nil || l.Record == nil || !l.Record.Stop {
		t.Fatal("the place is lost", r.titles())
	}
	r.must(request{Do: "next"})
	if r.s.recorder != nil || r.s.cur == nil {
		t.Error("it is still recorded, or nothing plays")
	}
	r.play(0.2)
}

// The sound goes on by itself, so a moment passes until the song begins.
func TestTheFirstTitle(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.s.set.RecordFolder = dir
	r.s.recordPassed(nil)
	r.s.lines = []*Line{{ID: 1, Track: *newPlace(RecordHere{Name: "x"})}, {ID: 2, Track: Track{Path: "/a", Title: "a"}}}
	r.s.recordPassed(r.s.lines[1])
	from := r.s.recorder.sink.from
	r.s.mark("a", "", from+Rate/10)
	r.s.mark("b", "", from+Rate/2)
	if m := r.s.recorder.cue.Marks; len(m) != 2 || m[0] != (Mark{0, "a", ""}) || m[1].Title != "b" || m[1].At < 0.4 {
		t.Error(m)
	}
	r.must(request{Do: "record"})
	r.play(0.2)
}

// A second place ends the recording of the first. When it can't start, the first
// goes on, and so does the show.
func TestTwoPlaces(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.s.set.RecordAs, r.s.set.RecordFolder = "flac", dir
	r.here("show", "", 0)
	r.add(song(t, dir, "one", 3, 0.1, 0))
	r.here("show", "", 0)
	r.add(song(t, dir, "two", 3, 0.3, 0))
	r.here("bad", song(t, dir, "file", 1, 0.1, 0), 0)
	r.add(song(t, dir, "three", 3, 0.2, 0))
	r.must(request{Do: "next"})
	r.play(5)
	if n := r.said("recorded"); len(n) != 1 || n[0].File != filepath.Join(dir, "show.flac") || n[0].Seconds < 2.9 || n[0].Seconds > 3.5 {
		t.Fatal(n)
	}
	r.play(3)
	if n := r.said("record-not-begun"); len(n) != 1 || n[0].Why != "record-folder" || n[0].File != "bad" || !n[0].Still {
		t.Fatal(n)
	}
	if r.s.cur == nil || r.s.cur.line.Title != "three" || r.s.recorder == nil {
		t.Fatal("the show or the recording before does not go on")
	}
	r.must(request{Do: "record"})
	r.play(0.5)
	areThere(t, dir, "show.flac", "show.cue", "show (2).flac", "show (2).cue")
}

func TestPlacesAreKept(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.add(song(t, dir, "one", 3, 0.1, 0))
	id := r.here("a", dir, 0)
	b, _ := json.Marshal(RecordHere{Name: "b, \"c\" <d>", Folder: dir + "/new"})
	r.must(request{Do: "record-here", Line: id, Settings: b})
	r.order(`>one Start recording: b, "c" <d>`)
	if a := r.ask(request{Do: "record-here", Line: r.line("one"), Settings: b}); a["ok"] != false {
		t.Error("a song became a place", a)
	}
	list := filepath.Join(dir, "list.m3u8")
	r.must(request{Do: "save", Path: list})
	r.must(request{Do: "open", Path: list, Replace: true})
	r.order(`>one Start recording: b, "c" <d>`)
	if h := r.s.lines[1].Record; h.Name != `b, "c" <d>` || h.Folder != dir+"/new" {
		t.Error(h)
	}
	// Copied, and taken back.
	r.must(request{Do: "add", Paths: []string{r.s.lines[1].Path}})
	if r.s.lines[2].Record == nil {
		t.Error("the copy is no place")
	}
	r.must(request{Do: "undo"})
	r.order(`>one Start recording: b, "c" <d>`)
	r.s.save()
	var k Kept
	if b, _ := os.ReadFile(r.s.keptFile); json.Unmarshal(b, &k) != nil || k.Lines[1].Record == nil {
		t.Error("it is not kept")
	}
	// Another program's playlist, or one that was damaged.
	os.WriteFile(list, []byte("#SONA-START-RECORDING {\"name\n#SONA-START-RECORDING {\"name\":\"../../x\",\"folder\":\"up\"}\n"), 0o644)
	got, _ := ReadPlaylist(list)
	if len(got) != 1 || got[0].Record.Name != "-..-x" || got[0].Record.Folder != "" {
		t.Error(got)
	}
}

// A person put it into the playlist that was made for an hour.
func TestAPlaceInAnHour(t *testing.T) {
	r, dir := newRig(t), t.TempDir() // It is 8 PM.
	r.s.set.RecordFolder = filepath.Join(dir, "recorded")
	longSongs(t, filepath.Join(dir, "A"), 1000, "one", "two", "three", "four", "five")
	r.plan(Entry{Name: "R", Take: takeHours, Paths: []string{filepath.Join(dir, "A")}})
	r.play(1)
	nine, _ := filepath.Glob(filepath.Join(r.s.playlistFolder, "*", "*December 26th, 2026 9_00 PM.m3u8"))
	if len(nine) == 0 {
		nine, _ = filepath.Glob(filepath.Join(r.s.playlistFolder, "*", "*December 26th, 2026 9*PM.m3u8"))
	}
	if len(nine) != 1 {
		t.Fatal(playlists(t, r))
	}
	b, _ := os.ReadFile(nine[0])
	os.WriteFile(nine[0], append([]byte(newPlace(RecordHere{Name: "Nine"}).Path+"\n"), b...), 0o644)
	r.nextHour()
	if n := r.said("recording"); len(n) != 1 || filepath.Base(n[0].File) != "Nine.mp3" {
		t.Error(n, r.titles())
	}
	if r.s.cur == nil {
		t.Error("nothing plays")
	}
}

func TestNamesOfRecordings(t *testing.T) {
	for typed, want := range map[string]string{" Friday ": "Friday", "a/b": "a-b", ".hidden": "hidden", "..": "", "x.MP3": "x",
		"x.flac": "x", "Vol. 2": "Vol. 2", "a\nb": "a b", ".mp3": "mp3", "": "", strings.Repeat("ü", 150): strings.Repeat("ü", 100)} {
		if got := tidyName(typed); got != want {
			t.Errorf("%q became %q", typed, got)
		}
	}
}

// Playlists with such a place work in the schedule too. Rotations of single
// songs take only the songs.
func TestPlacesInTheSchedule(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.s.set.RecordFolder = filepath.Join(dir, "recorded")
	a := song(t, dir, "a", 30, 0.1, 0)
	list := filepath.Join(dir, "list.m3u8")
	place := newPlace(RecordHere{Name: "x"}).Path
	os.WriteFile(list, []byte(a+"\n"+place+"\n"+a+"\n"), 0o644)
	if got := names((&Entry{Paths: []string{list}, Take: takeAll}).choose(Library{})); got != "a Start recording: x a" {
		t.Error(got)
	}
	if got := names((&Entry{Paths: []string{list}, Take: takeAll, Mix: true}).choose(Library{})); got != "Start recording: x a a" {
		t.Error(got)
	}
	if got := names((&Entry{Paths: []string{list}, Take: takeSongs, Count: 2}).choose(Library{})); got != "a a" {
		t.Error(got)
	}
	line := func(title string, length float64) *Line {
		return &Line{Track: Track{Path: "/" + title, Title: title, Length: length}}
	}
	p := &Line{Track: *newPlace(RecordHere{Name: "x"})}
	if got := names(after([]*Line{p, line("b", 60), line("c", 60)}, 70*time.Second)); got != "Start recording: x c" {
		t.Error(got)
	}
	os.WriteFile(list, []byte(place+"\n"+a+"\n"), 0o644)
	r.plan(Entry{Name: "News", Paths: []string{list}, Take: takeAll, Minute: evening + 1})
	r.skip(55 * time.Second)
	r.play(8)
	if n := r.said("recording"); len(n) != 1 || filepath.Base(n[0].File) != "x.mp3" {
		t.Fatal(n)
	}
	if n := r.said("scheduled"); len(n) != 1 || n[0].Count != 1 {
		t.Error(n)
	}
}
