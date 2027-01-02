package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestHourNames(t *testing.T) {
	for at, want := range map[time.Time]string{
		time.Date(2027, 1, 2, 13, 0, 0, 0, time.UTC):   "Saturday January 2nd, 2027 1:00 PM",
		time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC):    "Monday February 1st, 2027 12:00 AM",
		time.Date(2027, 3, 23, 12, 0, 0, 0, time.UTC):  "Tuesday March 23rd, 2027 12:00 PM",
		time.Date(2027, 11, 11, 11, 0, 0, 0, time.UTC): "Thursday November 11th, 2027 11:00 AM",
		time.Date(2027, 12, 31, 23, 0, 0, 0, time.UTC): "Friday December 31st, 2027 11:00 PM"} {
		if got := hourName(at); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
}

// Every hour of a year has the rotation that it should, and no other one.
func TestWhichRotationHasAnHour(t *testing.T) {
	days := func(d ...int) []int { return d }
	usual := &Entry{ID: 1, Name: "usual", Days: everyDay}
	night := &Entry{ID: 2, Name: "night", Days: days(4), Minute: 22 * 60, Until: 2 * 60} // Friday, over midnight
	xmas := &Entry{ID: 3, Name: "xmas", Days: everyDay, From: "12-20", To: "01-02"}
	july := &Entry{ID: 4, Name: "july", Days: days(0), Minute: 9 * 60, Until: 10 * 60, Months: []int{7}}
	all := []*Entry{usual, night, xmas, july}
	for _, e := range all {
		e.On, e.Take, e.Paths = true, takeHours, []string{"/x"}
		if err := e.tidy(); err != nil {
			t.Fatal(err)
		}
	}
	for at := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC); at.Year() < 2028; at = at.Add(time.Hour) {
		want := "usual"
		day, h := at.Weekday(), at.Hour()
		switch d := at.Format("01-02"); {
		case d >= "12-20" || d <= "01-02":
			want = "xmas"
		case at.Month() == time.July && day == time.Monday && h == 9:
			want = "july"
		case day == time.Friday && h >= 22, day == time.Saturday && h < 2:
			want = "night"
		}
		if got := rotationAt(all, at); got == nil || got.Name != want {
			t.Fatalf("%v: %v, not %s", at, got, want)
		}
	}
	if e := rotationAt(all[1:2], time.Date(2027, 1, 9, 2, 0, 0, 0, time.UTC)); e != nil {
		t.Error("it goes on after its end")
	}
	// The time of the year is for everything else in the schedule as well.
	e := Entry{Minute: 600, Days: everyDay, Months: []int{2}, Paths: []string{"/x"}}
	n := 0
	for at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC); at.Year() == 2027; at = at.Add(time.Hour) {
		if due, is := e.due(at, at.Add(time.Hour)); is {
			n++
			if due.Month() != time.February {
				t.Error(due)
			}
		}
	}
	if n != 28 {
		t.Error(n)
	}
}

// When the clocks change, no hour is left out and the count goes on.
func TestHoursWhenTheClocksChange(t *testing.T) {
	for _, zone := range []string{"America/Chicago", "Asia/Kolkata"} {
		z, err := time.LoadLocation(zone)
		if err != nil {
			t.Skip(err)
		}
		for at := time.Date(2027, 1, 1, 0, 0, 0, 0, z); at.Year() == 2027; at = at.Add(10 * time.Minute) {
			if top := topOf(at.Add(7 * time.Second)); top.Minute() != 0 || top.Second() != 0 || at.Sub(top) >= time.Hour || top.After(at) {
				t.Fatal(at, top)
			}
		}
	}
}

// longSongs makes long songs in small files: a thousand samples a second, one byte
// each.
func longSongs(t *testing.T, dir string, secs int, names ...string) {
	t.Helper()
	os.MkdirAll(dir, 0o755)
	var b bytes.Buffer
	b.WriteString("RIFF")
	n := uint32(secs * 1000)
	for _, v := range []any{36 + n, []byte("WAVEfmt "), uint32(16), uint16(1), uint16(1), uint32(1000), uint32(1000),
		uint16(1), uint16(8), []byte("data"), n, bytes.Repeat([]byte{140}, int(n))} {
		binary.Write(&b, binary.LittleEndian, v)
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name+".wav"), b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func playlists(t *testing.T, r *rig) (all []string) {
	files, _ := filepath.Glob(filepath.Join(r.s.playlistFolder, "*", "*.m3u8"))
	for _, f := range files {
		all = append(all, strings.TrimPrefix(f, r.s.playlistFolder+"/"))
	}
	return all
}

func TestFillingAnHour(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	longSongs(t, filepath.Join(dir, "A"), 600, "a1", "a2", "a3")
	longSongs(t, filepath.Join(dir, "B"), 300, "b1", "b2")
	os.Mkdir(filepath.Join(dir, "Empty"), 0o755)
	os.WriteFile(filepath.Join(dir, "B", "b0.wav"), []byte("nothing"), 0o644)
	e := &Entry{ID: 1, Name: "x", Take: takeHours, Paths: []string{filepath.Join(dir, "A"), filepath.Join(dir, "Empty"),
		filepath.Join(dir, "B")}}
	title := func(tracks []*Track) string {
		var all []string
		for _, x := range tracks {
			all = append(all, x.Title)
		}
		return strings.Join(all, " ")
	}
	// One of each folder in turn, until an hour is full, and on from there.
	m := newMaker(e, Library{}, 0)
	if got := title(m.fill(1)); got != "a1 b1 a2 b2 a3 b1 a1 b2" {
		t.Error(got)
	}
	// A new maker goes on where the old one was.
	if got := title(newMaker(e, Library{}, 0).fill(1)); got != "a2 b1 a3 b2 a1 b1 a2 b2" {
		t.Error(got)
	}
	// Songs that run into each other fill less.
	if got := newMaker(e, Library{}, 100).fill(1); len(got) < 10 {
		t.Error(title(got))
	}
	// Mixed: nothing twice in a row, and everything once before anything again.
	e = &Entry{ID: 1, Take: takeHours, Mix: true, Paths: e.Paths[:1]}
	m = newMaker(e, Library{}, 0)
	last := ""
	for range 50 {
		var round []string
		for range 3 {
			x := m.next(map[string]bool{})
			if x.Path == last {
				t.Fatal("twice in a row")
			}
			last = x.Path
			round = append(round, x.Title)
		}
		if slices.Sort(round); strings.Join(round, " ") != "a1 a2 a3" {
			t.Fatal(round)
		}
	}
	if x := newMaker(&Entry{Paths: []string{filepath.Join(dir, "Empty")}}, Library{}, 0).fill(1); len(x) != 0 {
		t.Error(x)
	}
}

func TestAPlaylistForEachHour(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	longSongs(t, filepath.Join(dir, "A"), 1000, "a1", "a2", "a3", "a4", "a5")
	id := r.plan(Entry{Name: "My/Rotation", Take: takeHours, Paths: []string{filepath.Join(dir, "A")}})
	r.play(1)
	some := playlists(t, r)
	if len(some) != 24 || !slices.Contains(some, "My-Rotation/Saturday December 26th, 2026 9:00 PM.m3u8") ||
		!slices.Contains(some, "My-Rotation/Sunday December 27th, 2026 8:00 PM.m3u8") {
		t.Fatal(len(some), some)
	}
	told := r.said("generating")
	if len(told) < 3 || told[0].Of != 24 || told[0].Count != 0 || told[len(told)-1].Count < 20 || told[len(told)-1].Songs != 5 {
		t.Error(told)
	}
	if n := r.said("generated"); len(n) != 1 || n[0].Count != 24 || n[0].At.Hour() != 21 {
		t.Error(n)
	}
	// At the top of the hour it comes, and replaces only what is left of the
	// hour before.
	own := song(t, dir, "own", 2, 0.1, 0)
	r.skip(time.Hour - 10*time.Second)
	r.play(12)
	r.order("*a1 >a2 a3 a4")
	if n := r.said("scheduled"); len(n) != 1 || n[0].File != "Saturday December 26th, 2026 9:00 PM" || n[0].Count != 4 {
		t.Error(n)
	}
	r.add(own)
	r.skip(time.Hour - 10*time.Second)
	r.play(12)
	r.order("*a1 >a5 a1 a2 a3 own")
	// The person changed the next one: so it plays, and it stays like that.
	next := filepath.Join(r.s.playlistFolder, "My-Rotation", "Saturday December 26th, 2026 11:00 PM.m3u8")
	b, _ := os.ReadFile(next)
	if !strings.Contains(string(b), "#PLAYLIST:My/Rotation, Saturday December 26th, 2026 11:00 PM\n") {
		t.Error(string(b))
	}
	os.WriteFile(next, append(b, []byte(own+"\n")...), 0o644)
	// One that was deleted is made when its time comes.
	os.Remove(filepath.Join(r.s.playlistFolder, "My-Rotation", "Sunday December 27th, 2026 12:00 AM.m3u8"))
	r.s.makeAgain = true
	r.skip(time.Hour - 10*time.Second)
	r.play(12)
	if got := r.titles(); !strings.HasSuffix(got, "own own") || strings.Count(got, " ") < 5 {
		t.Error(got)
	}
	// Other folders: what was made is made anew, and not what was changed.
	before, _ := os.ReadFile(next)
	longSongs(t, filepath.Join(dir, "B"), 1800, "b1", "b2")
	r.must(request{Do: "entry", Entry: id, Settings: []byte(fmt.Sprintf(`{"paths": [%q]}`, filepath.Join(dir, "B")))})
	r.play(1)
	if after, _ := os.ReadFile(next); string(after) != string(before) {
		t.Error("what the person changed was written over")
	}
	b, _ = os.ReadFile(filepath.Join(r.s.playlistFolder, "My-Rotation", "Sunday December 27th, 2026 3:00 AM.m3u8"))
	if strings.Contains(string(b), "a1.wav") || !strings.Contains(string(b), "b1.wav") {
		t.Error(string(b))
	}
	// Made once, and only more when there are few.
	r.said("")
	r.play(5)
	if n := r.said("generating"); len(n) != 0 {
		t.Error(n)
	}
	r.skip(13 * time.Hour)
	r.play(1)
	if n := r.said("generated"); len(n) != 1 || n[0].Count != 13 {
		t.Error(n)
	}
}

func TestOldPlaylistsGo(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	longSongs(t, filepath.Join(dir, "A"), 1800, "a1", "a2")
	id := r.plan(Entry{Name: "R", Take: takeHours, Paths: []string{filepath.Join(dir, "A")}})
	r.play(1)
	at := func(name string) string { return filepath.Join(r.s.playlistFolder, "R", name+".m3u8") }
	first, changed := at("Saturday December 26th, 2026 9:00 PM"), at("Saturday December 26th, 2026 10:00 PM")
	b, _ := os.ReadFile(first)
	copied, own := at("My copy"), at("My list")
	os.WriteFile(copied, b, 0o644)
	os.WriteFile(own, []byte("#EXTM3U\n/x.mp3\n"), 0o644)
	os.WriteFile(changed, append(b, '\n'), 0o644)
	r.skip(6 * 24 * time.Hour)
	r.play(1)
	if !exists(first) {
		t.Error("it is gone too early")
	}
	r.skip(36 * time.Hour)
	r.play(1)
	if exists(first) {
		t.Error("it is still there")
	}
	for _, p := range []string{copied, own, changed} {
		if !exists(p) {
			t.Error("the person's own is gone:", p)
		}
	}
	// With its rotation go those that are still to come, and nothing else.
	r.must(request{Do: "entry-remove", Entry: id})
	r.play(1)
	for _, p := range playlists(t, r) {
		if m, _ := readMade(filepath.Join(r.s.playlistFolder, p)); m.same && m.hour.After(r.s.now()) {
			t.Error(p)
		}
	}
	if !exists(own) {
		t.Error("the person's own is gone")
	}
}

// Off for a show of one's own, and on again in the middle of an hour.
func TestSwitchingTheScheduleOff(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	longSongs(t, filepath.Join(dir, "A"), 1000, "a1", "a2", "a3", "a4", "a5")
	r.plan(Entry{Name: "R", Take: takeHours, Paths: []string{filepath.Join(dir, "A")}})
	r.skip(time.Hour - 10*time.Second)
	r.play(12)
	r.order("*a1 >a2 a3 a4")
	r.add(song(t, dir, "own", 200, 0.1, 0))
	if a := r.must(request{Do: "schedule-use"}); a["dropped"] != 3.0 || !r.s.set.ScheduleOff || r.s.scheduled() {
		t.Error(a)
	}
	r.order("*a1 >own")
	r.must(request{Do: "undo"})
	r.order("*a1 >a2 a3 a4 own")
	r.must(request{Do: "undo"}) // the adding too
	r.must(request{Do: "clear"})
	r.said("")
	r.skip(72 * time.Hour)
	r.play(5)
	r.order("*a1 >")
	if n := r.said("generating"); len(n) != 0 {
		t.Error("playlists are made while the schedule is off")
	}
	// The settings window does not switch it.
	r.must(request{Do: "set", Settings: []byte(`{"schedule_off": false}`)})
	if !r.s.set.ScheduleOff {
		t.Error("it was switched on by the settings")
	}
	r.must(request{Do: "stop", Now: true})
	r.skip(20 * time.Minute)
	r.must(request{Do: "schedule-use", On: true})
	r.play(1)
	if n := r.said("generated"); len(n) != 1 || n[0].Count != 25 {
		t.Error(n)
	}
	// 20 minutes of the hour are over: the first song of it, and the break.
	if got := len(r.s.lines) - r.s.pos; got != 2 || r.s.cur == nil {
		t.Error(got, r.titles())
	}
	// Kept over a restart.
	r.must(request{Do: "schedule-use"})
	again := NewShow(NewMixer(), r.s.settingsFile, r.s.keptFile)
	again.Load()
	if !again.set.ScheduleOff || again.scheduled() {
		t.Error("it is on after a restart")
	}
}

func TestRotationTrouble(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.plan(Entry{Name: "None", Take: takeHours, Paths: []string{filepath.Join(dir, "gone")}})
	r.play(3)
	if n := r.said("schedule-empty"); len(n) != 1 || n[0].Entry != "None" {
		t.Error(n)
	}
	for _, bad := range []string{`{"paths":["/x"],"days":[1],"from":"02-30","to":"03-01"}`, `{"paths":["/x"],"days":[1],"from":"02-03"}`} {
		if a := r.ask(request{Do: "entry", Settings: []byte(bad)}); a["why"] != "bad-dates" {
			t.Error(a)
		}
	}
	// It can't be written: that is said, and it plays all the same.
	r, dir = rigIn(t), t.TempDir()
	longSongs(t, filepath.Join(dir, "A"), 1800, "a1", "a2")
	os.WriteFile(r.s.playlistFolder, nil, 0o644)
	r.plan(Entry{Name: "R", Take: takeHours, Paths: []string{filepath.Join(dir, "A")}})
	r.play(3)
	if n := r.said("not-generated"); len(n) != 1 || !n[0].Urgent {
		t.Error(n)
	}
	r.skip(time.Hour - 10*time.Second)
	r.play(12)
	if r.s.cur == nil {
		t.Error("nothing plays")
	}
}

// New songs in a folder come into the playlists that are made already.
func TestNewSongsInAFolder(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	a, c := filepath.Join(dir, "A"), filepath.Join(dir, "C")
	longSongs(t, a, 1000, "a1", "a2")
	longSongs(t, c, 1000, "c1")
	id := r.plan(Entry{Name: "R", Take: takeHours, Paths: []string{a}})
	r.plan(Entry{Name: "Other", Take: takeHours, Minute: 300, Until: 360, Paths: []string{c}})
	look := func() { // as often as it takes to be sure
		for range 3 {
			r.skip(scanEvery + time.Second)
			r.play(0.2)
		}
	}
	all := func() string {
		text := ""
		for _, p := range playlists(t, r) {
			b, _ := os.ReadFile(filepath.Join(r.s.playlistFolder, p))
			text += string(b)
		}
		return text
	}
	r.play(1)
	r.said("")
	look()
	if len(r.said("generating"))+len(r.said("folders-changed")) != 0 {
		t.Error("made anew, and nothing has changed")
	}
	mine := filepath.Join(r.s.playlistFolder, "R", "Saturday December 26th, 2026 10:00 PM.m3u8")
	b, _ := os.ReadFile(mine)
	b = append(b, []byte("/mine.mp3\n")...)
	os.WriteFile(mine, b, 0o644)
	// In a folder inside the folder, too.
	longSongs(t, filepath.Join(a, "New album"), 1000, "n1", "n2")
	look()
	if n := r.said("folders-changed"); len(n) != 1 || n[0].Entry != "R" || n[0].Count != 2 || n[0].Gone != 0 {
		t.Error(n)
	}
	if n := r.said("generated"); len(n) != 1 || n[0].Count != 22 { // not the other rotation's, and not the changed one
		t.Error(n)
	}
	if text := all(); !strings.Contains(text, "n1.wav") || !strings.Contains(text, "n2.wav") {
		t.Error(text)
	}
	if now, _ := os.ReadFile(mine); string(now) != string(b) {
		t.Error("what the person changed was written over")
	}
	// A song that is still being copied waits.
	r.said("")
	r.s.quiet = time.Hour
	old := time.Now().Add(-2 * time.Hour)
	filepath.WalkDir(a, func(p string, _ os.DirEntry, _ error) error { return os.Chtimes(p, old, old) })
	longSongs(t, a, 1000, "late")
	look()
	if n := r.said("folders-changed"); len(n) != 0 {
		t.Error(n)
	}
	late, _ := filepath.Glob(filepath.Join(a, "late*"))
	os.Chtimes(late[0], old, old)
	look()
	if n := r.said("folders-changed"); len(n) != 1 || n[0].Count != 1 {
		t.Error(n)
	}
	// One that is gone is not played any more.
	r.said("")
	os.Remove(late[0])
	look()
	if n := r.said("folders-changed"); len(n) != 1 || n[0].Gone != 1 || n[0].Count != 0 {
		t.Error(n)
	}
	if strings.Contains(all(), "late.wav") {
		t.Error("a song that is gone is still in a playlist")
	}
	// A disk that is not there: what was made stays. It comes back with more.
	r.said("")
	os.Rename(a, a+" away")
	look()
	if !strings.Contains(all(), "n1.wav") || len(r.said("schedule-empty")) != 0 {
		t.Error("the playlists of a disk that is away are gone")
	}
	longSongs(t, a+" away", 1000, "back")
	os.Rename(a+" away", a)
	r.s.quiet = 0
	look()
	if n := r.said("folders-changed"); len(n) != 1 || n[0].Count != 1 || !strings.Contains(all(), "back.wav") {
		t.Error(n)
	}
	// What came while the program was closed is found after the start.
	longSongs(t, a, 1000, "closed")
	r.s.watched = nil
	look()
	if !strings.Contains(all(), "closed.wav") {
		t.Error("new songs from before the start are not found")
	}
	// Not while the schedule is off; but when it is on again.
	r.must(request{Do: "schedule-use"})
	longSongs(t, a, 1000, "off")
	r.said("")
	look()
	if len(r.said("folders-changed")) != 0 {
		t.Error("looked while the schedule is off")
	}
	r.must(request{Do: "schedule-use", On: true})
	look()
	if !strings.Contains(all(), "off.wav") {
		t.Error("not found after it was switched on")
	}
	r.must(request{Do: "entry-remove", Entry: id})
}

// It is also said when a song comes right after the rotation was made.
func TestANewSongRightAway(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	longSongs(t, dir, 1000, "a1")
	r.plan(Entry{Name: "R", Take: takeHours, Paths: []string{dir}})
	r.play(1)
	longSongs(t, dir, 1000, "a2")
	for range 3 {
		r.skip(scanEvery + time.Second)
		r.play(0.2)
	}
	if n := r.said("folders-changed"); len(n) != 1 || n[0].Count != 1 {
		t.Error(n)
	}
}

// Every hour belongs to one playlist, and the playlists follow each other.
func TestPlaylistsForSomeHours(t *testing.T) {
	every := []int{0, 1, 2, 3, 4, 5, 6}
	york, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip(err)
	}
	day := func(h int) time.Time { return time.Date(2027, 1, 6, h, 0, 0, 0, york) }
	usual := func(n int) *Entry { return &Entry{ID: 1, On: true, Take: takeHours, Days: every, Every: n} }
	news := &Entry{ID: 2, On: true, Take: takeHours, Days: every, Minute: 14 * 60, Until: 15 * 60, Every: 6}
	text := func(all []*Entry, from, hours int) string {
		out := ""
		for h := range hours {
			if at := day(from + h); starts(all, at) {
				b := blockAt(all, at)
				out += fmt.Sprintf("%d:%d+%d ", b.e.ID, at.Hour(), b.hours)
			}
		}
		return strings.TrimSpace(out)
	}
	for _, x := range []struct {
		all   []*Entry
		hours int
		want  string
	}{
		{[]*Entry{usual(6)}, 24, "1:0+6 1:6+6 1:12+6 1:18+6"},
		{[]*Entry{usual(24)}, 48, "1:0+24 1:0+24"},
		{[]*Entry{usual(6), news}, 24, "1:0+6 1:6+6 1:12+2 2:14+1 1:15+3 1:18+6"},
		{[]*Entry{{ID: 3, On: true, Take: takeHours, Days: every, Minute: 6 * 60, Until: 11 * 60, Every: 2}}, 24, "3:6+2 3:8+2 3:10+1"},
		{[]*Entry{{ID: 4, On: true, Take: takeHours, Days: []int{2}, Minute: 22 * 60, Until: 4 * 60, Every: 4}}, 48, "4:22+4 4:2+2"},
	} {
		if got := text(x.all, 0, x.hours); got != x.want {
			t.Errorf("%s, and not %s", got, x.want)
		}
	}
	// Also in the nights in which the clocks change.
	for _, from := range []time.Time{time.Date(2027, 3, 13, 12, 0, 0, 0, york), time.Date(2027, 11, 6, 12, 0, 0, 0, york)} {
		for n := 1; n <= 24; n++ {
			all := []*Entry{usual(n), news}
			for h := range 48 {
				at := from.Add(time.Duration(h) * time.Hour)
				b := blockAt(all, at)
				end := b.at.Add(time.Duration(b.hours) * time.Hour)
				if b.e == nil || at.Before(b.at) || !at.Before(end) || !starts(all, b.at) || !starts(all, end) {
					t.Fatal(n, at, b)
				}
			}
		}
	}
}

// nextHour plays over the next full hour.
func (r *rig) nextHour() {
	now := r.s.now()
	r.skip(topOf(now).Add(time.Hour - 4*time.Second).Sub(now))
	r.play(6)
}

func TestLoadingEverySomeHours(t *testing.T) {
	r, dir := newRig(t), t.TempDir() // It is 8 PM.
	longSongs(t, filepath.Join(dir, "A"), 1000, "a1", "a2", "a3", "a4", "a5")
	id := r.plan(Entry{Name: "R", Take: takeHours, Every: 6, Paths: []string{filepath.Join(dir, "A")}})
	r.play(1)
	if got := playlists(t, r); len(got) != 4 {
		t.Fatal(got)
	}
	if n := r.said("generated"); len(n) != 1 || n[0].Count != 4 || n[0].Bad != 0 {
		t.Error(n)
	}
	// At the next hour it goes into the one that began at 6 PM.
	r.nextHour()
	if n := r.said("scheduled"); len(n) != 1 || n[0].File != "Saturday December 26th, 2026 6:00 PM" || n[0].Count != 12 {
		t.Error(n)
	}
	if n := r.said("loading"); len(n) < 1 || n[0].File != "Saturday December 26th, 2026 6:00 PM" {
		t.Error(n)
	}
	r.said("")
	for range 2 {
		r.nextHour()
	}
	if n := r.said("loading"); len(n) != 0 {
		t.Error("loaded in the middle", n)
	}
	r.nextHour()
	if n := r.said("scheduled"); len(n) != 1 || n[0].File != "Sunday December 27th, 2026 12:00 AM" || n[0].Count != 22 {
		t.Error(n)
	}
	// Another length: all of them are made anew.
	r.said("")
	r.must(request{Do: "entry", Entry: id, Settings: []byte(`{"every": 2}`)})
	r.play(1)
	if n := r.said("generated"); len(n) != 1 || n[0].Count != 12 {
		t.Error(n)
	}
}

func TestLoadingTrouble(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	a := filepath.Join(dir, "A")
	longSongs(t, a, 1000, "a1", "a2", "a3", "a4", "a5")
	r.plan(Entry{Name: "R", Take: takeHours, Paths: []string{a}})
	r.play(1)
	// A song that is gone, and one that is none: the others play.
	nine := filepath.Join(r.s.playlistFolder, "R", "Saturday December 26th, 2026 9:00 PM.m3u8")
	os.WriteFile(filepath.Join(dir, "broken.mp3"), []byte("no sound"), 0o644)
	os.WriteFile(nine, []byte(fmt.Sprintf("#EXTM3U\n%s/gone.mp3\n%s/broken.mp3\n%s/a1.wav\n%s/a2.wav\n", dir, dir, a, a)), 0o644)
	r.nextHour()
	r.order("*a1 >a2")
	if n := r.said("scheduled"); len(n) != 1 || n[0].Bad != 2 || strings.Join(n[0].Names, " ") != "gone broken" {
		t.Error(n)
	}
	// The whole drive is gone: what is left plays on, and it is tried again.
	r.s.watched, r.s.scanWait = nil, 24*time.Hour // not noticed before
	r.s.scanned = r.s.now()
	os.Rename(a, a+" away")
	r.said("")
	r.nextHour()
	if n := r.said("load-failed"); len(n) != 1 || n[0].Why != "missing" || !n[0].Urgent {
		t.Fatal(n)
	}
	r.order("*a1 >a2")
	os.Rename(a+" away", a)
	r.play(25)
	if n := r.said("scheduled"); len(n) != 1 || r.s.trouble != nil || r.s.set.ScheduleOff {
		t.Error(n)
	}
	// This time it does not come back. The schedule is switched off.
	before := r.titles()
	os.Rename(a, a+" away")
	r.said("")
	r.nextHour()
	for range 7 {
		r.skip(18 * time.Second)
		r.play(3)
	}
	if n := r.said("load-failed"); len(n) != 1 {
		t.Error(n)
	}
	n := r.said("schedule-stopped")
	if len(n) != 1 || n[0].Entry != "R" || n[0].Why != "missing" || !r.s.set.ScheduleOff || r.s.cur == nil || r.titles() != before {
		t.Fatal(n, r.titles(), before)
	}
	r.said("")
	r.nextHour()
	r.nextHour()
	if n := r.said("loading"); len(n) != 0 {
		t.Error("it goes on, and was stopped")
	}
	os.Rename(a+" away", a)
	r.must(request{Do: "schedule-use", On: true})
	r.play(1)
	if n := r.said("scheduled"); len(n) != 1 || r.s.hourOf == 0 {
		t.Error(n)
	}
	// Errors are said at the end of the making, too.
	os.WriteFile(filepath.Join(a, "0 bad.mp3"), []byte("no sound"), 0o644)
	r.said("")
	r.plan(Entry{Name: "Two", Take: takeHours, Minute: 60, Until: 120, Paths: []string{a}, Days: []int{0, 1, 2, 3, 4, 5, 6}})
	r.play(1)
	if n := r.said("generated"); len(n) != 1 || n[0].Bad != 1 || n[0].Names[0] != "0 bad" {
		t.Error(n)
	}
}

// Started with the computer, the hour that is running begins, but only when the
// schedule is on.
func TestStartWithTheComputer(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	longSongs(t, filepath.Join(dir, "A"), 1000, "a1", "a2", "a3", "a4", "a5")
	if a := r.must(request{Do: "schedule-start"}); a["on"] != false {
		t.Error("an empty schedule is on")
	}
	r.plan(Entry{Name: "R", Take: takeHours, Paths: []string{filepath.Join(dir, "A")}})
	r.must(request{Do: "schedule-use"})
	r.skip(20 * time.Minute)
	if a := r.must(request{Do: "schedule-start"}); a["on"] != false {
		t.Error("the schedule is off, and it says on")
	}
	r.play(2)
	if r.s.cur != nil || len(playlists(t, r)) != 0 {
		t.Error("it plays, and the schedule is off")
	}
	// With the schedule off, the person has the running order for themselves.
	r.add(song(t, dir, "own", 2, 0.1, 0))
	r.must(request{Do: "clear"})
	r.nextHour()
	if len(r.s.lines) != 0 {
		t.Error("something came back:", r.titles())
	}
	r.s.set.ScheduleOff = false // as it was when the computer was switched off
	r.s.automatic = false
	r.said("")
	if a := r.must(request{Do: "schedule-start"}); a["on"] != true {
		t.Error(a)
	}
	r.play(2)
	if r.s.cur == nil || !r.s.automatic {
		t.Error("nothing plays")
	}
	titles := r.titles()
	r.must(request{Do: "schedule-start"})
	r.play(2)
	if r.titles() != titles {
		t.Error("it was started twice")
	}
}
