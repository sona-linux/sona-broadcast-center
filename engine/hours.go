package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Rotations: entries of the schedule that have a playlist for each hour. The
// playlists are made ahead, as files that the person can read, change, copy
// and delete. At the top of an hour its playlist comes into the running order.
// What is over is deleted after some days, but never a playlist that somebody
// else made or changed.

const (
	hoursAhead    = 24    // playlists are made for so many hours
	hoursLeft     = 12    // and more are made when there are fewer than that
	unknownLength = 210.0 // seconds, for a song that does not say how long it is
	madeMark      = "#SONA-GENERATED"
	sayEvery      = 5 * time.Second  // how often it is said how far it has come
	scanEvery     = 30 * time.Second // how often the folders of the rotations are looked into
	quiet         = 20 * time.Second // a file that changed since then may still be on its way; less than scanEvery
)

// topOf is the beginning of the hour. It counts back from the moment itself, so
// it is right when the clocks change, too.
func topOf(at time.Time) time.Time {
	return at.Add(-time.Duration(at.Minute())*time.Minute - time.Duration(at.Second())*time.Second -
		time.Duration(at.Nanosecond()))
}

// hourName is how people say it: Saturday January 2nd, 2027 1:00 PM.
func hourName(at time.Time) string {
	d, end := at.Day(), "th"
	if d/10 != 1 {
		switch d % 10 {
		case 1:
			end = "st"
		case 2:
			end = "nd"
		case 3:
			end = "rd"
		}
	}
	return at.Format("Monday January ") + fmt.Sprint(d) + end + at.Format(", 2006 3:04 PM")
}

// ----- when -----

// inSeason is whether an entry plays at this time of the year.
func (e *Entry) inSeason(day time.Time) bool {
	if len(e.Months) > 0 && !slices.Contains(e.Months, int(day.Month())) {
		return false
	}
	if e.From == "" {
		return true
	}
	d := day.Format("01-02")
	if e.From <= e.To {
		return e.From <= d && d <= e.To
	}
	return d >= e.From || d <= e.To // over New Year
}

func (e *Entry) onDay(day time.Time) bool {
	return slices.Contains(e.Days, (int(day.Weekday())+6)%7) && e.inSeason(day)
}

// covers is whether a rotation has the hour that begins then. One that goes
// over midnight belongs to the day on which it began.
func (e *Entry) covers(at time.Time) bool {
	h, from, to := at.Hour(), e.Minute/60, e.Until/60
	if from < to {
		return from <= h && h < to && e.onDay(at)
	}
	return h >= from && e.onDay(at) ||
		h < to && e.onDay(time.Date(at.Year(), at.Month(), at.Day()-1, 12, 0, 0, 0, at.Location()))
}

// narrow says how special a rotation is: less is more special.
func (e *Entry) narrow() []int {
	year := 366
	if len(e.Months) > 0 {
		year = 30 * len(e.Months)
	}
	if e.From != "" {
		from, _ := yearly(e.From)
		to, _ := yearly(e.To)
		year = min(year, (to.YearDay()-from.YearDay()+366)%366+1)
	}
	return []int{year, len(e.Days), ((e.Until-e.Minute)/60+23)%24 + 1, -int(e.ID)}
}

// rotationAt is the one rotation that has an hour. The most special one takes
// the place of the others: Christmas in December, and the usual one all year.
func rotationAt(all []*Entry, at time.Time) (best *Entry) {
	for _, e := range all {
		if e.On && e.Take == takeHours && e.covers(at) &&
			(best == nil || slices.Compare(e.narrow(), best.narrow()) < 0) {
			best = e
		}
	}
	return best
}

var errDates = errors.New("bad-dates")

// yearly reads a date of every year, such as 12-24. 2028 has a February 29.
func yearly(date string) (time.Time, error) { return time.Parse("2006-01-02", "2028-"+date) }

func (e *Entry) tidyYear() error {
	e.Months = slices.DeleteFunc(slices.Clone(e.Months), func(m int) bool { return m < 1 || m > 12 })
	slices.Sort(e.Months)
	if e.Months = slices.Compact(e.Months); len(e.Months) == 12 {
		e.Months = nil
	}
	if e.From == "" && e.To == "" {
		return nil
	}
	_, err := yearly(e.From)
	_, err2 := yearly(e.To)
	if err != nil || err2 != nil {
		return errDates
	}
	return nil
}

// ----- a playlist that was made here -----

func sumOf(b []byte) string {
	h := fnv.New64a()
	h.Write(b)
	return fmt.Sprintf("%016x", h.Sum64())
}

// what is the number of everything that decides which songs come. When it
// changes, the playlists that were made before are not right any more.
func (e *Entry) what() string {
	b, _ := json.Marshal([]any{e.Paths, e.Mix})
	return sumOf(b)
}

// made is what a playlist says about how it was made.
type made struct {
	id   int64
	what string
	in   string // the songs that were in the folders then, as a number
	hour time.Time
	same bool // nobody has changed it since
}

// readMade reads that. Of a playlist that somebody else made there is nothing.
func readMade(path string) (m made, there bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return m, exists(path)
	}
	_, rest, ok := bytes.Cut(b, []byte("\n"+madeMark+" "))
	line, songs, ok2 := bytes.Cut(rest, []byte("\n"))
	var hour int64
	var sum string
	if !ok || !ok2 {
		return m, true
	}
	if n, _ := fmt.Sscan(string(line), &m.id, &m.what, &m.in, &hour, &sum); n != 5 {
		return made{}, true
	}
	m.hour, m.same = time.Unix(hour, 0), sum == sumOf(songs)
	return m, true
}

func writeMade(path string, e *Entry, at time.Time, tracks []*Track) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	songs := bytes.TrimPrefix(playlistText(tracks), []byte("#EXTM3U\n"))
	head := fmt.Sprintf("#EXTM3U\n#PLAYLIST:%s, %s\n%s %d %s %s %d %s\n", e.Name, hourName(at), madeMark, e.ID, e.what(),
		e.in, at.Unix(), sumOf(songs))
	return writeWhole(path, append([]byte(head), songs...), 0o644)
}

// fileFor is where the playlist of an hour is. Some disks, such as USB sticks
// from Windows, take no colon in a name: there it is 1-00 PM.
func (e *Entry) fileFor(at time.Time) string {
	path := filepath.Join(e.folder, hourName(at)+".m3u8")
	if _, err := os.Lstat(path); err != nil {
		if other := filepath.Join(e.folder, strings.ReplaceAll(filepath.Base(path), ":", "-")); exists(other) {
			return other
		}
	}
	return path
}

func exists(path string) bool { _, err := os.Lstat(path); return err == nil }

// missing is whether the playlist of an hour has to be made, or made anew.
func (e *Entry) missing(at time.Time) bool {
	m, there := readMade(e.fileFor(at))
	return !there || m.same && (m.id != e.ID || m.what != e.what() || e.in != "" && m.in != e.in)
}

// ----- what is in the folders -----

// inside gives the songs in each folder and playlist of a rotation. A file that
// is still being copied waits, unless there is nothing else.
func (e *Entry) inside(l Library) [][]string {
	all := make([][]string, len(e.Paths))
	for i, path := range e.Paths {
		songs := l.inside(path)
		all[i] = slices.DeleteFunc(slices.Clone(songs), func(song string) bool {
			if l.quiet == 0 {
				return false
			}
			st, err := os.Stat(song)
			if err != nil {
				return false
			}
			age := time.Since(st.ModTime())
			return age >= 0 && age < l.quiet
		})
		if len(all[i]) == 0 {
			all[i] = songs
		}
	}
	return all
}

func sumInside(in [][]string) string {
	b, _ := json.Marshal(in)
	return sumOf(b)
}

// watched is what was found in the folders of a rotation.
type watched struct {
	what  string          // of the entry
	last  string          // the number of what was there the last time
	in    string          // and of what the playlists are made from
	songs map[string]bool // the same, or those of the first look
}

// watchFolders looks whether songs came into the folders of the rotations or
// went out of them. Then the playlists of the hours to come are made anew. It
// waits until two looks in a row find the same, so that a whole album that is
// being copied is one change. This is done by looking, as a network folder
// tells nobody when something changes in it.
func (s *Show) watchFolders(now time.Time) {
	if since := now.Sub(s.scanned); s.scanning || since >= 0 && since < s.scanWait {
		return
	}
	all := slices.DeleteFunc(s.rotations(), func(e *Entry) bool { return !e.On })
	if len(all) == 0 {
		s.watched = nil
		return
	}
	l := s.library()
	s.scanning = true
	s.later(func() func() {
		began := time.Now()
		found := make([][][]string, len(all))
		for i, e := range all {
			found[i] = e.inside(l)
		}
		// A slow disk or network has its rest: it is not read all the time.
		wait := max(scanEvery, 20*time.Since(began))
		return func() {
			s.scanning, s.scanned, s.scanWait = false, s.now(), wait
			before := s.watched
			s.watched = map[int64]*watched{}
			for i, e := range all {
				if o := s.entry(e.ID); o == nil || o.what() != e.what() {
					continue // It was changed meanwhile.
				}
				w := before[e.ID]
				if w == nil || w.what != e.what() {
					w = &watched{what: e.what()}
				}
				s.watched[e.ID] = w
				s.foundInside(e, w, found[i])
			}
		}
	})
}

func (s *Show) foundInside(e *Entry, w *watched, in [][]string) {
	songs := map[string]bool{}
	for i, some := range in {
		for _, song := range some {
			if song != e.Paths[i] || exists(song) { // A folder that is gone stands for itself.
				songs[song] = true
			}
		}
	}
	if w.last == "" {
		w.songs = songs // What comes after the first look is new.
	}
	sum := sumInside(in)
	same := sum == w.last
	w.last = sum
	if !same || sum == w.in {
		return
	}
	if len(songs) == 0 {
		w.in = "" // What was made stays, until there are songs again.
		return
	}
	if w.songs != nil {
		added, gone := 0, 0
		for song := range songs {
			if !w.songs[song] {
				added++
			}
		}
		for song := range w.songs {
			if !songs[song] {
				gone++
			}
		}
		if added+gone > 0 {
			s.tell(Note{What: "folders-changed", Entry: e.Name, Count: added, Gone: gone})
		}
	}
	w.in, w.songs = sum, songs
	s.makeAgain = true
}

// ----- making one -----

// pool is a song, folder or playlist of a rotation, and the songs in it.
type pool struct {
	path  string
	songs []string
	marks []string // as in Entry.Played
}

// maker makes the playlists of one rotation. It reads the disk, so it works on
// a copy of the entry, beside the loop.
type maker struct {
	e       *Entry
	pools   []*pool
	had     map[string]bool // the marks that came in this round
	bad     map[string]bool // files that can't be read
	known   map[string]*Track
	last    string // the song that came last
	overlap float64
}

func newMaker(e *Entry, l Library, overlap float64) *maker {
	m := &maker{e: e, had: map[string]bool{}, bad: map[string]bool{}, known: map[string]*Track{}, overlap: overlap}
	known := map[string]bool{}
	in := e.inside(l)
	e.in = sumInside(in)
	for i, path := range e.Paths {
		p, times := &pool{path: path}, map[string]int{}
		for _, song := range in[i] {
			times[song]++
			mark := fmt.Sprintf("%d %s", times[song], song)
			p.songs, p.marks = append(p.songs, song), append(p.marks, mark)
			known[mark] = true
		}
		m.pools = append(m.pools, p)
	}
	e.Played = slices.DeleteFunc(e.Played, func(mark string) bool { return !known[mark] })
	for _, mark := range e.Played {
		m.had[mark] = true
	}
	return m
}

// next is the next song: from the next folder in turn, and there one that has
// not come in this round. used are those of this hour.
func (m *maker) next(used map[string]bool) *Track {
	at := slices.IndexFunc(m.pools, func(p *pool) bool { return p.path == m.e.Turn })
	for empty := 0; empty < len(m.pools); {
		at = (at + 1) % len(m.pools)
		p := m.pools[at]
		var open []int
		look := func() {
			open = nil
			for i, mark := range p.marks {
				if !m.had[mark] && !m.bad[p.songs[i]] {
					open = append(open, i)
				}
			}
		}
		if look(); len(open) == 0 { // All have had their turn: a new round.
			for _, mark := range p.marks {
				delete(m.had, mark)
			}
			m.e.Played = slices.DeleteFunc(m.e.Played, func(mark string) bool { return !m.had[mark] })
			look()
		}
		if len(open) == 0 {
			empty++
			continue
		}
		// Not twice in an hour, and not twice in a row, if there is another one.
		for _, no := range []func(string) bool{
			func(s string) bool { return used[s] || s == m.last }, func(s string) bool { return s == m.last }} {
			others := slices.DeleteFunc(slices.Clone(open), func(i int) bool { return no(p.songs[i]) })
			if len(others) > 0 {
				open = others
				break
			}
		}
		i := open[0]
		if m.e.Mix {
			i = open[rand.IntN(len(open))]
		}
		t := m.known[p.songs[i]]
		if t == nil {
			var err error
			if t, err = Probe(p.songs[i]); err != nil {
				m.bad[p.songs[i]] = true
				at-- // The same folder again: it still has its turn.
				continue
			}
			m.known[t.Path] = t
		}
		m.had[p.marks[i]] = true
		m.e.Played = append(m.e.Played, p.marks[i])
		m.e.Turn, m.last = p.path, t.Path
		return t
	}
	return nil
}

// hour chooses songs until an hour is full. The last one may go over it.
func (m *maker) hour() []*Track {
	var tracks []*Track
	used := map[string]bool{}
	for secs := 0.0; secs < 3600 && len(tracks) < scheduleMost; {
		t := m.next(used)
		if t == nil {
			break
		}
		tracks = append(tracks, t)
		used[t.Path] = true
		length := t.Length
		if length <= 0 {
			length = unknownLength
		}
		secs += max(length-m.overlap, 0)
	}
	return tracks
}

// write makes the playlist of an hour.
func (m *maker) write(at time.Time) ([]*Track, error) {
	tracks := m.hour()
	if len(tracks) == 0 {
		return nil, nil
	}
	path := m.e.fileFor(at)
	err := writeMade(path, m.e, at, tracks)
	if err != nil && strings.Contains(filepath.Base(path), ":") {
		err = writeMade(filepath.Join(m.e.folder, strings.ReplaceAll(filepath.Base(path), ":", "-")), m.e, at, tracks)
	}
	return tracks, err
}

// load gives the songs of an hour, from its playlist as it is now: the person
// may have changed it. Without one it is made.
func (e *Entry) load(l Library, at time.Time, overlap float64) []*Line {
	if !e.missing(at) {
		return found(l.inside(e.fileFor(at)))
	}
	tracks, _ := newMaker(e, l, overlap).write(at) // Without a file it still plays.
	var lines []*Line
	for _, t := range tracks {
		lines = append(lines, &Line{Track: *t})
	}
	return lines
}

// cleanUp deletes playlists that were made here, that nobody changed, and that
// are over for so many days (0 is never) or stand for an hour to come that has
// another one now.
func cleanUp(root string, now time.Time, days float64, wanted map[string]bool) {
	folders, _ := os.ReadDir(root)
	for _, f := range folders {
		dir := filepath.Join(root, f.Name())
		files, _ := os.ReadDir(dir) // nothing, if it is not a folder
		gone := false
		for _, x := range files {
			path := filepath.Join(dir, x.Name())
			if filepath.Ext(path) != ".m3u8" || !x.Type().IsRegular() {
				continue
			}
			m, _ := readMade(path)
			name := hourName(m.hour.In(now.Location()))
			if !m.same || strings.ReplaceAll(fileTitle(path), ":", "-") != strings.ReplaceAll(name, ":", "-") {
				continue // It belongs to the person.
			}
			old := days > 0 && now.Sub(m.hour) > time.Duration(days*24)*time.Hour+time.Hour
			if old || m.hour.After(now) && !wanted[path] {
				gone = os.Remove(path) == nil || gone
			}
		}
		if gone {
			os.Remove(dir) // which works only when nothing is left in it
		}
	}
}

// ----- the show's side of it -----

func usualPlaylistFolder() string { return filepath.Join(musicFolder(), "Sona Broadcast Playlists") }

// rotations are copies of the entries that have a playlist for each hour.
func (s *Show) rotations() (all []*Entry) {
	names := map[string]bool{}
	for _, e := range s.byNumber() {
		if e.Take != takeHours {
			continue
		}
		c := *e
		c.Played = slices.Clone(e.Played)
		name := strings.TrimLeft(strings.ReplaceAll(e.Name, "/", "-"), ". ")
		if r := []rune(name); len(r) > 60 {
			name = strings.TrimSpace(string(r[:60]))
		}
		if name == "" || names[strings.ToLower(name)] {
			name = strings.TrimSpace(fmt.Sprintf("%s (%d)", name, e.ID))
		}
		names[strings.ToLower(name)] = true
		c.folder = filepath.Join(s.playlistFolder, name)
		if w := s.watched[e.ID]; w != nil && w.what == e.what() {
			c.in = w.in
		}
		all = append(all, &c)
	}
	return all
}

func (s *Show) byNumber() []*Entry {
	all := slices.Clone(s.schedule)
	slices.SortFunc(all, func(a, b *Entry) int { return cmp.Compare(a.ID, b.ID) })
	return all
}

// keepTurn takes over how far a rotation has come, unless it was changed or
// removed meanwhile.
func (s *Show) keepTurn(c *Entry) {
	if e := s.entry(c.ID); e != nil && e.Take == c.Take && e.what() == c.what() {
		e.Turn, e.Played = c.Turn, c.Played
	}
}

// makePlaylists makes the playlists of the coming hours, when there are too few.
func (s *Show) makePlaylists(now time.Time) {
	if s.making || s.set.ScheduleOff {
		return
	}
	ahead := s.madeUntil.Sub(now)
	if !s.makeAgain && !s.resume && ahead > hoursLeft*time.Hour && ahead <= (hoursAhead+1)*time.Hour {
		return
	}
	all, l, resume := s.rotations(), s.library(), s.resume
	s.making, s.makeAgain, s.resume = true, false, false
	mine := s.makeNumber.Load()
	root, days, overlap := s.playlistFolder, s.set.KeepPlaylists, s.set.Overlap
	s.later(func() func() {
		type hour struct {
			e  *Entry
			at time.Time
		}
		var need []hour
		wanted := map[string]bool{}
		first := topOf(now)
		until := first.Add((hoursAhead + 1) * time.Hour)
		if !resume {
			first = first.Add(time.Hour)
		}
		for at := first; at.Before(until); at = at.Add(time.Hour) {
			if e := rotationAt(all, at); e != nil {
				if e.missing(at) {
					need = append(need, hour{e, at})
				} else {
					wanted[e.fileFor(at)] = true
				}
			}
		}
		if len(need) > 0 {
			s.post <- func() { s.tell(Note{What: "generating", Of: len(need)}) }
		}
		makers, empty, n, said := map[*Entry]*maker{}, map[*Entry]bool{}, 0, time.Now()
		var trouble error
		for i, h := range need {
			if s.makeNumber.Load() != mine {
				break
			}
			if time.Since(said) > s.sayEvery {
				said = time.Now()
				s.post <- func() { s.tell(Note{What: "generating", Count: i, Of: len(need)}) }
			}
			if empty[h.e] {
				continue
			}
			if makers[h.e] == nil {
				makers[h.e] = newMaker(h.e, l, overlap)
			}
			var tracks []*Track
			if tracks, trouble = makers[h.e].write(h.at); trouble != nil {
				break
			}
			if len(tracks) == 0 {
				empty[h.e] = true
				s.post <- func() { s.tell(Note{What: "schedule-empty", Entry: h.e.Name, Urgent: true}) }
				continue
			}
			wanted[h.e.fileFor(h.at)] = true
			n++
		}
		stopped := s.makeNumber.Load() != mine
		if !stopped {
			cleanUp(root, now, days, wanted)
		}
		return func() {
			s.making = false
			s.madeUntil = until
			for e := range makers {
				s.keepTurn(e)
			}
			if len(makers) > 0 {
				s.saveSchedule()
			}
			switch {
			case trouble != nil:
				s.madeUntil = now.Add((hoursLeft + 1) * time.Hour) // again in an hour
				s.tell(Note{What: "not-generated", Why: reason(trouble), Urgent: true})
			case n > 0 && !stopped:
				s.tell(Note{What: "generated", Count: n, At: until})
			}
			if resume && stopped {
				s.resume = true
			} else if resume && !s.set.ScheduleOff {
				s.resumeHour()
			}
		}
	})
}

// resumeHour goes into the hour that is running, where it would be by now.
func (s *Show) resumeHour() {
	now := s.now()
	at := topOf(now)
	e := rotationAt(s.rotations(), at)
	if e == nil {
		return
	}
	l, overlap := s.library(), s.set.Overlap
	s.later(func() func() {
		lines := e.load(l, at, overlap)
		for over := now.Sub(at).Seconds(); len(lines) > 1 && over >= lines[0].Length && lines[0].Length > 0; {
			over -= lines[0].Length
			lines = lines[1:]
		}
		return func() {
			if s.set.ScheduleOff || s.entry(e.ID) == nil {
				return
			}
			s.keepTurn(e)
			s.saveSchedule()
			s.bring(e, lines, at)
		}
	})
}

// dropHour takes out what is left of the hour before. What the person added
// stays.
func (s *Show) dropHour() (dropped int) {
	rest := slices.DeleteFunc(slices.Clone(s.lines[s.pos:]), func(l *Line) bool { return l.Hour })
	dropped = len(s.lines) - s.pos - len(rest)
	s.lines = append(slices.Clone(s.lines[:s.pos]), rest...)
	return dropped
}

// useSchedule switches the whole schedule on or off, as for a show with one's
// own playlists. Its entries stay as they are.
func (s *Show) useSchedule(on bool) reply {
	if on != s.set.ScheduleOff {
		return reply{"ok": true}
	}
	s.set.ScheduleOff = !on
	s.newSet, s.newSchedule = true, true
	s.saveSettings()
	s.scheduleSeen = s.now()
	s.makeNumber.Add(1)
	a := reply{"ok": true}
	if on {
		s.makeAgain, s.resume = true, true
	} else if before := len(s.lines); before > 0 {
		s.remember("schedule-off")
		if n := s.dropHour(); n > 0 {
			a["dropped"] = n
			s.ordered()
		} else {
			s.undo = s.undo[:len(s.undo)-1]
		}
	}
	return a
}
