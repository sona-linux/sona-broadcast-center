package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The clock of a rig starts on Saturday, December 26, 2026, at 20:00.
const evening = 20 * 60

var everyDay = []int{0, 1, 2, 3, 4, 5, 6}

func (r *rig) plan(e Entry) int64 {
	r.t.Helper()
	if e.Days == nil {
		e.Days = everyDay
	}
	e.On = true
	b, _ := json.Marshal(e)
	return int64(r.must(request{Do: "entry", Settings: b})["entry"].(float64))
}

// skip sets the clock forward, as if nothing happened meanwhile.
func (r *rig) skip(d time.Duration) {
	was := r.s.now
	r.s.now = func() time.Time { return was().Add(d) }
	r.s.scheduleSeen = r.s.now()
}

func songs(t *testing.T, dir string, names ...string) {
	t.Helper()
	os.MkdirAll(dir, 0o755)
	for _, n := range names {
		song(t, dir, n, 30, 0.1, 0)
	}
}

func TestTheScheduleStartsTheShow(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	songs(t, filepath.Join(dir, "morning"), "2 b", "10 c", "1 a")
	list := filepath.Join(dir, "list.m3u8")
	if err := WritePlaylist(list, []*Track{{Path: filepath.Join(dir, "morning", "10 c.wav"), Title: "c"}, {}}); err != nil {
		t.Fatal(err)
	}
	r.plan(Entry{Minute: evening + 1, Paths: []string{filepath.Join(dir, "morning"), list}})
	r.play(59)
	r.order(">")
	r.play(2)
	// The folder in the order of its names, then the playlist without its break.
	r.order("*1 a >2 b 10 c 10 c")
	n := r.said("scheduled")
	if len(n) != 1 || n[0].Entry != "morning" || n[0].Count != 4 || n[0].Why != "" {
		t.Fatal(n)
	}
	steady(t, "the program", r.program, 60.2, 60.9, 0.1)
	r.said("") // forget it
	r.skip(24*time.Hour - 10*time.Second)
	r.play(12)
	if len(r.said("scheduled")) != 1 {
		t.Error("it did not come on the next day")
	}
}

// What is playing ends first, goes at once, or everything is played first.
func TestWhereTheScheduleGoes(t *testing.T) {
	for start, want := range map[string]string{
		startAfter: "*one >x two", startNow: "one *x >two", startEnd: "*one >two x"} {
		t.Run(start, func(t *testing.T) {
			r, dir := newRig(t), t.TempDir()
			r.add(song(t, dir, "one", 200, 0.1, 0), song(t, dir, "two", 200, 0.1, 0))
			r.must(request{Do: "next"})
			r.plan(Entry{Minute: evening + 1, Paths: []string{song(t, dir, "x", 20, 0.3, 0)}, Start: start})
			r.play(62)
			r.order(want)
			r.must(request{Do: "undo"})
			if start != startNow {
				r.order("*one >two")
			}
		})
	}
}

func TestTwoAtTheSameTime(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.add(song(t, dir, "one", 200, 0.1, 0))
	r.must(request{Do: "next"})
	for _, name := range []string{"a", "b"} {
		r.plan(Entry{Minute: evening + 1, Paths: []string{song(t, dir, name, 20, 0.1, 0)}, Start: startNow})
	}
	r.play(62)
	r.order("one *a >b")
}

// Nobody is talked over, and who starts each song by hand goes on doing so.
func TestTheScheduleWaits(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.plan(Entry{Minute: evening + 1, Paths: []string{song(t, dir, "x", 20, 0.1, 0)}})
	r.must(request{Do: "microphone", On: true})
	r.play(62)
	r.order(">x")
	if n := r.said("scheduled"); len(n) != 1 || n[0].Why != "waits" {
		t.Fatal(n)
	}
	r.must(request{Do: "talk"})
	r.order("*x >")
}

func TestDays(t *testing.T) {
	saturday := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	e := Entry{Minute: 6 * 60, Days: []int{0}} // on Mondays
	var got []string
	for at := saturday; at.Before(saturday.AddDate(0, 0, 21)); at = at.Add(time.Hour) {
		if due, is := e.due(at, at.Add(time.Hour)); is {
			got = append(got, due.Format("Jan 2 15:04"))
		}
	}
	if want := "Dec 28 06:00 Jan 4 06:00 Jan 11 06:00"; strings.Join(got, " ") != want {
		t.Errorf("%v, not %s", got, want)
	}
	// The clocks change: still at six, and once a day.
	zone, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Skip(err)
	}
	for _, day := range []time.Time{time.Date(2027, 3, 13, 12, 0, 0, 0, zone), time.Date(2027, 11, 6, 12, 0, 0, 0, zone)} {
		for _, minute := range []int{6 * 60, 90, 150} {
			e, n := Entry{Minute: minute, Days: everyDay}, 0
			for at := day; at.Before(day.Add(48 * time.Hour)); at = at.Add(time.Minute) {
				if due, is := e.due(at, at.Add(time.Minute)); is {
					n++
					if minute == 6*60 && due.Hour() != 6 {
						t.Error(due)
					}
				}
			}
			if n != 2 {
				t.Errorf("%d times in two days around %v, at minute %d", n, day, minute)
			}
		}
	}
}

func names(lines []*Line) string {
	var all []string
	for _, l := range lines {
		all = append(all, l.Title)
	}
	return strings.Join(all, " ")
}

func TestRotation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	songs(t, filepath.Join(dir, "A"), "a", "b", "c", "d", "e")
	songs(t, filepath.Join(dir, "B"), "f")
	os.Mkdir(filepath.Join(dir, "Empty"), 0o755)
	paths := []string{filepath.Join(dir, "A"), filepath.Join(dir, "Empty"), filepath.Join(dir, "B")}
	check := func(e Entry, want ...string) {
		t.Helper()
		for i, w := range want {
			if got := names(e.choose(Library{})); got != w {
				t.Errorf("time %d: %q, not %q", i+1, got, w)
			}
		}
	}
	check(Entry{Paths: paths, Take: takeAll}, "a b c d e f", "a b c d e f")
	check(Entry{Paths: paths, Take: takeOne}, "a b c d e", "f", "a b c d e")
	check(Entry{Paths: paths, Take: takeSongs, Count: 4}, "a b c d", "e f a b", "c d e f", "a b c d")
	check(Entry{Paths: paths[:1], Take: takeSongs, Count: 9}, "a b c d e", "a b c d e")

	// A file that can't be read is made up for, and a new one is taken up.
	os.WriteFile(filepath.Join(dir, "A", "b.wav"), []byte("nothing"), 0o644)
	e := Entry{Paths: paths[:1], Take: takeSongs, Count: 2}
	check(e, "a c")
	e.choose(Library{})
	songs(t, filepath.Join(dir, "A"), "cc")
	if got := names(e.choose(Library{})); got != "cc d" {
		t.Error(got)
	}

	// Mixed: everything comes once before anything comes again.
	e = Entry{Paths: []string{paths[0], paths[2]}, Take: takeSongs, Count: 1, Mix: true}
	orders := map[string]bool{}
	for range 12 {
		var round []string
		for range 5 {
			round = append(round, names(e.choose(Library{})))
		}
		orders[strings.Join(round, " ")] = true
		slices.Sort(round)
		if len(slices.Compact(round)) != 5 {
			t.Fatal(round)
		}
		e.choose(Library{}) // the sixth
	}
	if len(orders) < 2 {
		t.Error("nothing is mixed")
	}
}

func TestChangingTheSchedule(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	x := song(t, dir, "x", 20, 0.1, 0)
	for why, e := range map[string]string{
		"no-paths": `{"days": [1]}`, "no-days": `{"paths": ["/x"], "days": [9]}`} {
		if a := r.ask(request{Do: "entry", Settings: []byte(e)}); a["why"] != why {
			t.Error(a)
		}
	}
	id := r.plan(Entry{Minute: evening + 1, Paths: []string{x}})
	r.plan(Entry{Minute: 60, Paths: []string{x}, Name: "early"})
	if r.s.schedule[0].Name != "early" || !r.s.scheduled() {
		t.Error("the schedule is not in the order of the day")
	}
	// Another time, another day, and the rotation stays.
	r.s.entry(id).Turn = x
	r.must(request{Do: "entry", Entry: id, Settings: []byte(`{"minute": 1202, "days": [5, 5]}`)})
	e := r.s.entry(id)
	if e.Minute != evening+2 || !slices.Equal(e.Days, []int{5}) || len(e.Paths) != 1 || e.Turn != x {
		t.Error(*e)
	}
	r.play(62)
	r.order(">")
	r.must(request{Do: "entry-use", Entry: id})
	r.play(62)
	r.order(">")
	// It is kept, also the rotation.
	again := NewShow(NewMixer(), r.s.settingsFile, r.s.keptFile)
	again.Load()
	if len(again.schedule) != 2 || again.entry(id) == nil || again.entry(id).On || again.entry(id).Turn != x {
		t.Error(again.schedule)
	}
	r.must(request{Do: "entry-remove", Entry: id})
	if a := r.ask(request{Do: "entry-use", Entry: id, On: true}); a["why"] != "gone-entry" {
		t.Error(a)
	}
}

func TestScheduleTrouble(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.plan(Entry{Minute: evening + 1, Paths: []string{filepath.Join(dir, "gone")}, Name: "Gone"})
	r.play(62)
	if n := r.said("schedule-empty"); len(n) != 1 || n[0].Entry != "Gone" || !n[0].Urgent {
		t.Fatal(n)
	}
	// The computer slept: what is long over is not played.
	r.plan(Entry{Minute: evening + 60, Paths: []string{song(t, dir, "x", 20, 0.1, 0)}})
	seen := r.s.scheduleSeen
	r.skip(3 * time.Hour)
	r.s.scheduleSeen = seen
	r.play(1)
	if n := r.said("schedule-missed"); len(n) != 1 || n[0].At.Hour() != 21 {
		t.Fatal(n)
	}
	r.order(">")
	// The clock is set back a little: nothing comes twice.
	r.skip(time.Date(2026, 12, 27, 20, 59, 30, 0, time.UTC).Sub(r.s.now()))
	r.play(60)
	r.order("x >")
	r.skip(-time.Minute)
	r.play(62)
	r.order("x >")
}

// The engine stays for the schedule, and its running order does not grow for
// ever.
func TestAScheduleForMonths(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	x := song(t, dir, "x", 1, 0.1, 0)
	id := r.plan(Entry{Minute: evening + 2, Paths: []string{x}})
	delete(r.s.windows, r.window)
	r.play(70)
	if r.s.over {
		t.Fatal("the engine ended, and the schedule with it")
	}
	for range pastKept + 50 {
		r.s.lines = append(r.s.lines, &Line{Track: Track{Path: x, Title: "old"}, State: "played"})
	}
	r.s.pos = len(r.s.lines)
	r.play(52)
	if n := len(r.s.lines); n != pastKept+1 || r.s.lines[n-1].Title != "x" {
		t.Error(n, r.titles())
	}
	r.s.entry(id).On = false
	r.s.aloneSince = r.s.now()
	r.play(65)
	if !r.s.over {
		t.Error("without a schedule the engine stays for nobody")
	}
}

func TestAFolderThatIsALink(t *testing.T) {
	dir := t.TempDir()
	real, link := filepath.Join(dir, "real"), filepath.Join(dir, "link")
	os.Mkdir(real, 0o755)
	os.WriteFile(filepath.Join(real, "1.mp3"), nil, 0o644)
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if got := expand([]string{link}); len(got) != 1 || got[0] != filepath.Join(link, "1.mp3") {
		t.Error(got)
	}
}
