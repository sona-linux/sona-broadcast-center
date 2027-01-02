package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The schedule: songs, folders and playlists that come into the running order
// by themselves, at a time of the day, on some days of the week. It belongs to
// the engine, so it goes on without a window.

// Entry is one line of the schedule. It is kept in
// ~/.config/sona-broadcast/schedule.json, with how far its rotation has come.
type Entry struct {
	ID     int64    `json:"id"`
	On     bool     `json:"on"`
	Name   string   `json:"name"`
	Minute int      `json:"minute"` // of the day: 6:30 is 390
	Days   []int    `json:"days"`   // 0 is Monday, 6 is Sunday
	Paths  []string `json:"paths"`  // songs, folders, playlists
	Take   string   `json:"take"`   // what comes each time: see below
	Count  int      `json:"count"`  // how many, for "songs"
	Mix    bool     `json:"mix"`    // in an order of chance
	Start  string   `json:"start"`  // see below

	Until  int    `json:"until,omitempty"`  // for "hours": the minute of the day when it ends; the same as minute is 24 hours
	Every  int    `json:"every,omitempty"`  // for "hours": a new playlist every so many hours; 0 is 1
	Months []int  `json:"months,omitempty"` // 1 is January; none is all of them
	From   string `json:"from,omitempty"`   // every year from this date, such as 12-01,
	To     string `json:"to,omitempty"`     // to this one

	Turn   string   `json:"turn,omitempty"`   // the path that came last, for "one"
	Played []string `json:"played,omitempty"` // what came in this round, for "songs"
	last   time.Time
	folder string // where its playlists are, for "hours"
	in     string // the number of the songs in its folders, for "hours"; empty when not known
}

// What an entry takes each time.
const (
	takeAll   = "all"   // everything
	takeOne   = "one"   // one of its paths, the next one each time
	takeSongs = "songs" // some songs, going on where it stopped the last time
	takeHours = "hours" // a playlist for each hour: see hours.go
)

// When an entry starts.
const (
	startAfter = "after" // when the song that is playing ends
	startNow   = "now"   // at once; what is playing fades out
	startEnd   = "end"   // after everything in the running order
)

const (
	scheduleMost = 500             // songs that come at one time; more are for the next times
	lateBy       = 5 * time.Minute // later than that, something is not started any more
	pastKept     = 200             // songs that have played and stay in the running order
)

var (
	errNoDays  = errors.New("no-days")
	errNoPaths = errors.New("no-paths")
)

func (e *Entry) tidy() error {
	e.Name = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(e.Name))
	e.Minute = min(max(e.Minute, 0), 24*60-1)
	e.Count = min(max(e.Count, 1), scheduleMost)
	e.Days = slices.DeleteFunc(slices.Clone(e.Days), func(d int) bool { return d < 0 || d > 6 })
	slices.Sort(e.Days)
	e.Days = slices.Compact(e.Days)
	var paths []string
	for _, p := range e.Paths {
		if filepath.IsAbs(p) && !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
	}
	e.Paths = paths
	if e.Take != takeOne && e.Take != takeSongs && e.Take != takeHours {
		e.Take = takeAll
	}
	e.Until = min(max(e.Until, 0), 24*60) % (24 * 60)
	if e.Take == takeHours {
		e.Minute, e.Until = e.Minute/60*60, e.Until/60*60
		e.Every = min(max(e.Every, 1), 24)
	} else {
		e.Until, e.Every = 0, 0
	}
	if err := e.tidyYear(); err != nil {
		return err
	}
	if e.Start != startNow && e.Start != startEnd {
		e.Start = startAfter
	}
	switch {
	case len(e.Paths) == 0:
		return errNoPaths
	case len(e.Days) == 0:
		return errNoDays
	}
	if e.Name == "" {
		e.Name = fileTitle(e.Paths[0])
	}
	return nil
}

// due is the last time that this entry had to start after one moment and until
// another one.
func (e *Entry) due(after, until time.Time) (at time.Time, is bool) {
	for back := range 8 {
		at = time.Date(until.Year(), until.Month(), until.Day()-back, 0, e.Minute, 0, 0, until.Location())
		if !at.After(after) {
			return at, false
		}
		if !at.After(until) && e.onDay(at) {
			return at, true
		}
	}
	return at, false
}

// inside gives the songs in a path.
func (l Library) inside(path string) []string {
	return slices.DeleteFunc(l.whole(path), isPlace)
}

// whole gives the songs in a path, and the places where a recording starts. Talk
// breaks are left out: nobody may be there to end them.
func (l Library) whole(path string) []string {
	if !isPlaylist(path) {
		if l.step != nil {
			return expandTold([]string{path}, l.step)
		}
		return expand([]string{path})
	}
	tracks, _ := l.playlist(path)
	var all []string
	for _, t := range tracks {
		if !t.isBreak() {
			all = append(all, t.Path)
		}
	}
	return all
}

// choose takes what comes this time, and moves the rotation on. It reads the
// disk, so it works on a copy of the entry, beside the loop.
func (e *Entry) choose(l Library) []*Line {
	paths, take, count := e.Paths, e.Take, e.Count
	if take == takeOne {
		// The next one that has something in it.
		at := slices.Index(paths, e.Turn) + 1
		for n := range len(e.Paths) {
			e.Turn = e.Paths[(at+n)%len(e.Paths)]
			if paths = []string{e.Turn}; len(l.inside(e.Turn)) > 0 {
				break
			}
		}
	}
	var songs []string
	for _, p := range paths {
		songs = append(songs, l.inside(p)...)
	}
	if take != takeSongs {
		if len(songs) <= scheduleMost {
			var all []string
			for _, p := range paths {
				all = append(all, l.whole(p)...)
			}
			if e.Mix {
				rand.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
				// Recordings start before everything, and stop after it.
				turn := func(path string) int {
					switch {
					case path == stopMark:
						return 1
					case isPlace(path):
						return -1
					}
					return 0
				}
				slices.SortStableFunc(all, func(a, b string) int { return turn(a) - turn(b) })
			}
			e.Played = nil
			return found(all)
		}
		count = scheduleMost
	}
	// The same song can be in a playlist more than once.
	times := map[string]int{}
	marks := make([]string, len(songs))
	for i, p := range songs {
		times[p]++
		marks[i] = fmt.Sprintf("%d %s", times[p], p)
	}
	var lines []*Line
	had, now := map[string]bool{}, map[string]bool{} // in this round, and this time
	for _, m := range e.Played {
		had[m] = true
	}
	for round := 0; round < 2 && len(lines) < count; round++ {
		for len(lines) < count {
			var open []int
			for i, m := range marks {
				if !now[m] && !had[m] {
					open = append(open, i)
				}
			}
			if len(open) == 0 {
				break
			}
			if e.Mix {
				rand.Shuffle(len(open), func(i, j int) { open[i], open[j] = open[j], open[i] })
			}
			var some []string
			for _, i := range open[:min(count-len(lines), len(open))] {
				some = append(some, songs[i])
				e.Played = append(e.Played, marks[i])
				had[marks[i]], now[marks[i]] = true, true
			}
			lines = append(lines, found(some)...) // Those that can't be played are made up for.
		}
		if len(lines) < count {
			e.Played = nil // All have had their turn: a new round.
			clear(had)
		}
	}
	return lines
}

// found reads the songs, and leaves out those that can't be read.
func found(paths []string) []*Line {
	var lines []*Line
	for _, t := range ProbeAll(paths) {
		if t != nil {
			lines = append(lines, &Line{Track: *t})
		}
	}
	return lines
}

// ----- the show's side of it -----

func (s *Show) entry(id int64) *Entry {
	for _, e := range s.schedule {
		if e.ID == id {
			return e
		}
	}
	return nil
}

func (s *Show) scheduled() bool {
	return !s.set.ScheduleOff && slices.ContainsFunc(s.schedule, func(e *Entry) bool { return e.On })
}

func (s *Show) saveSchedule() {
	s.newSchedule = true
	if err := writeJSON(s.scheduleFile, s.schedule); err != nil {
		s.tell(Note{What: "not-saved", Why: err.Error(), Urgent: true})
	}
}

// watchSchedule starts what is due. After the computer slept, or its clock was
// set, what is long over is only said.
func (s *Show) watchSchedule(now time.Time) {
	before := s.scheduleSeen
	s.scheduleSeen = now
	if s.set.ScheduleOff {
		return
	}
	s.watchFolders(now)
	s.makePlaylists(now)
	if s.trouble != nil && !s.loading && !now.Before(s.trouble.next) {
		s.resumeHour()
	}
	if before.IsZero() || !now.After(before) {
		return
	}
	type start struct {
		e  *Entry
		at time.Time
		b  block // for a rotation
	}
	var begin []start
	for _, e := range s.schedule {
		if !e.On || e.Take == takeHours {
			continue
		}
		at, is := e.due(before, now)
		if !is || at.Equal(e.last) {
			continue
		}
		e.last = at
		if now.Sub(at) > lateBy {
			s.tell(Note{What: "schedule-missed", Entry: e.Name, At: at, Urgent: true})
			continue
		}
		begin = append(begin, start{e: e, at: at})
	}
	// The hour comes last, after what else begins then, such as the news.
	if hour := topOf(now); hour.After(before) && !hour.Equal(s.lastHour) {
		// In the middle of a playlist for some hours, only one that is not
		// loaded yet comes.
		if b := blockAt(s.rotations(), hour); b.e != nil && (b.at.Equal(hour) || s.hourOf != b.e.ID) {
			e := b.e
			s.lastHour = hour
			if now.Sub(hour) > lateBy {
				s.tell(Note{What: "schedule-missed", Entry: e.Name, At: hour, Urgent: true})
				s.hourOf = 0 // The next hour goes into it.
			} else {
				begin = append(begin, start{e, hour, b})
			}
		}
	}
	if len(begin) == 0 {
		return
	}
	// All of one moment together, so that they come in the order they have.
	slices.SortStableFunc(begin, func(a, b start) int { return a.at.Compare(b.at) })
	copies := make([]Entry, len(begin))
	for i, x := range begin {
		copies[i] = *x.e
		copies[i].Played = slices.Clone(x.e.Played)
	}
	l, overlap := s.library(), s.set.Overlap
	s.later(func() func() {
		lines, bad := make([][]*Line, len(copies)), make([]failures, len(copies))
		for i := range copies {
			if copies[i].Take == takeHours {
				b := &begin[i].b
				b.e = &copies[i]
				lines[i], bad[i] = b.load(l, overlap, s.loadTold(*b, true))
				lines[i] = after(lines[i], begin[i].at.Sub(b.at))
				continue
			}
			lines[i] = copies[i].choose(l)
		}
		return func() {
			for i := range copies {
				c := &copies[i]
				// It may have been changed or removed meanwhile.
				if c.Take == takeHours {
					if s.set.ScheduleOff || s.entry(c.ID) == nil {
						continue
					}
					s.keepTurn(c)
					s.hourLoaded(begin[i].b, lines[i], bad[i], begin[i].at)
					continue
				} else if e := s.entry(c.ID); e != nil {
					e.Turn, e.Played = c.Turn, c.Played
				}
				s.bring(c, lines[i], begin[i].at, nil, bad[i])
			}
			s.saveSchedule()
		}
	})
}

// bring puts what an entry has chosen into the running order. b is the playlist
// of a rotation.
func (s *Show) bring(e *Entry, lines []*Line, due time.Time, b *block, bad failures) {
	if songsIn(lines) == 0 {
		s.tell(Note{What: "schedule-empty", Entry: e.Name, Urgent: true})
		return
	}
	s.remember("schedule")
	s.forgetPast()
	if e.Take == takeHours {
		// The recording of the hour before stops, also when its playlist was too
		// long to get to that place.
		old := lastPlace(slices.DeleteFunc(slices.Clone(s.lines[s.pos:]), func(l *Line) bool { return !l.Hour }))
		s.dropHour()
		if s.recorder != nil && old != nil && old.Record.Stop {
			lines = slices.Insert(lines, 0, &Line{Track: old.Track})
		}
	}
	at := len(s.lines)
	// Two entries for the same moment: the second waits for the first.
	behind := s.cur != nil && s.cur.line.due.Equal(due)
	if e.Start != startEnd {
		at = s.pos
		for at < len(s.lines) && s.lines[at].due.Equal(due) {
			at++
			behind = true
		}
	}
	secs := 0.0
	for _, l := range lines {
		l.ID, l.due, l.Hour = s.newID(), due, e.Take == takeHours
		secs += l.Length
	}
	s.lines = slices.Insert(s.lines, at, lines...)
	s.ordered()
	n := Note{What: "scheduled", Entry: e.Name, Count: songsIn(lines), Seconds: secs, Bad: len(bad.names), Names: bad.some()}
	if b != nil {
		n.File = hourName(b.at)
	}
	now := e.Start == startNow && !behind
	first := s.cur == nil && s.automatic && !s.micOn && s.upNext() == lines[0]
	if !now && !first && s.upNext() == lines[0] && (s.cur == nil || !s.automatic) {
		n.Why = "waits" // Somebody talks, or starts each song by hand.
	}
	s.tell(n)
	if now || first {
		s.next(false)
	}
}

// forgetPast takes away what has long been played, as a schedule can run for
// months.
func (s *Show) forgetPast() {
	if s.pos > pastKept {
		s.lines, s.pos = slices.Clone(s.lines[s.pos-pastKept:]), pastKept
	}
}

// changeEntry takes new values for an entry of the schedule, or a new entry.
func (s *Show) changeEntry(r *request) reply {
	e := Entry{On: true}
	old := s.entry(r.Entry)
	if old != nil {
		e = *old
		e.Paths, e.Days, e.Months = slices.Clone(e.Paths), slices.Clone(e.Days), slices.Clone(e.Months) // The old ones stay until all is right.
	} else if r.Entry != 0 {
		return refused("gone-entry")
	}
	if err := json.Unmarshal(r.Settings, &e); err != nil {
		return reply{"ok": false, "why": "not-understood", "detail": err.Error()}
	}
	if err := e.tidy(); err != nil {
		return outcome(err)
	}
	if old != nil {
		e.ID, e.Turn, e.Played, e.last = old.ID, old.Turn, old.Played, old.last
		*old = e
	} else {
		e.ID, e.Turn, e.Played = 1, "", nil
		for _, o := range s.schedule {
			e.ID = max(e.ID, o.ID+1)
		}
		s.schedule = append(s.schedule, &e)
	}
	s.sortSchedule()
	s.changedSchedule()
	return reply{"ok": true, "entry": e.ID}
}

// changedSchedule is called when the person changed it: other playlists may be
// needed now.
func (s *Show) changedSchedule() {
	s.saveSchedule()
	s.makeAgain = true
	s.makeNumber.Add(1)
	if s.trouble != nil {
		s.trouble.next = s.now() // It may be right now.
	}
}

func (s *Show) sortSchedule() {
	slices.SortStableFunc(s.schedule, func(a, b *Entry) int { return a.Minute - b.Minute })
}

func (s *Show) useEntry(e *Entry, r *request) reply {
	e.On = r.On
	s.changedSchedule()
	return reply{"ok": true}
}

func (s *Show) removeEntry(e *Entry, _ *request) reply {
	s.schedule = slices.DeleteFunc(s.schedule, func(o *Entry) bool { return o == e })
	s.changedSchedule()
	return reply{"ok": true}
}

// scheduleNow is the schedule as the window is told it, without the rotation.
func (s *Show) scheduleNow() []Entry {
	all := []Entry{}
	for _, e := range s.schedule {
		c := *e
		c.Played = nil
		all = append(all, c)
	}
	return all
}

func (s *Show) loadSchedule() {
	aside, err := readJSON(s.scheduleFile, &s.schedule)
	if aside != "" || err != nil {
		s.schedule = nil
		if aside == "" {
			aside = err.Error()
		}
		s.tell(Note{What: "unreadable-schedule", Why: aside, Urgent: true})
	}
	s.schedule = slices.DeleteFunc(s.schedule, func(e *Entry) bool { return e == nil || e.tidy() != nil })
	s.sortSchedule()
}
