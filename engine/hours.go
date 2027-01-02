package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"maps"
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
	loadAgain     = 20 * time.Second // a playlist that could not be loaded is tried again so soon,
	loadFor       = 2 * time.Minute  // and for so long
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

// block is a playlist of a rotation: when it begins, and for how many hours.
type block struct {
	e     *Entry
	at    time.Time
	hours int
}

func (e *Entry) every() int { return max(e.Every, 1) }

// starts is whether a playlist begins with this hour: when the rotation does,
// and then every so many hours. It counts the hours of the clock, so that a
// playlist for 6 hours begins at the same times also when the clocks change.
func starts(all []*Entry, at time.Time) bool {
	e, before := rotationAt(all, at), at.Add(-time.Hour)
	if e == nil || e.every() == 1 || rotationAt(all, before) != e {
		return e != nil
	}
	place := func(at time.Time) int { return (at.Hour() - e.Minute/60 + 24) % 24 }
	return place(at)/e.every() != place(before)/e.every() || place(at) < place(before)
}

// blockAt is the playlist that an hour belongs to; without a rotation its e is
// nil.
func blockAt(all []*Entry, at time.Time) block {
	b := block{e: rotationAt(all, at), at: at}
	if b.e == nil {
		return b
	}
	for back := 0; back < 25 && !starts(all, b.at); back++ {
		b.at = b.at.Add(-time.Hour)
	}
	for b.hours = 1; b.hours < 25; b.hours++ {
		if next := b.at.Add(time.Duration(b.hours) * time.Hour); rotationAt(all, next) != b.e || starts(all, next) {
			break
		}
	}
	return b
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
	long int  // hours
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
	m.long = 1 // The first ones did not say it.
	if n, _ := fmt.Sscan(string(line), &m.id, &m.what, &m.in, &hour, &sum, &m.long); n < 5 {
		return made{}, true
	}
	m.hour, m.same = time.Unix(hour, 0), sum == sumOf(songs)
	return m, true
}

func writeMade(path string, b block, tracks []*Track) error {
	e, at := b.e, b.at
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	songs := bytes.TrimPrefix(playlistText(tracks), []byte("#EXTM3U\n"))
	head := fmt.Sprintf("#EXTM3U\n#PLAYLIST:%s, %s\n%s %d %s %s %d %s %d\n", e.Name, hourName(at), madeMark, e.ID, e.what(),
		e.in, at.Unix(), sumOf(songs), b.hours)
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

// missing is whether a playlist has to be made, or made anew.
func (b block) missing() bool {
	e := b.e
	m, there := readMade(e.fileFor(b.at))
	return !there || m.same && (m.long != b.hours || m.id != e.ID || m.what != e.what() || e.in != "" && m.in != e.in)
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
			if l.step != nil {
				l.step(false) // This takes its time on a network too.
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
	read    func() // called after each file that was read, or nil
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
			t, err = Probe(p.songs[i])
			if m.read != nil {
				m.read()
			}
			if err != nil {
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

// fill chooses songs until so many hours are full. The last one may go over it.
func (m *maker) fill(hours int) []*Track {
	var tracks []*Track
	used := map[string]bool{}
	for secs := 0.0; secs < float64(hours*3600) && len(tracks) < hours*scheduleMost; {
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

// write makes a playlist.
func (m *maker) write(b block) ([]*Track, error) {
	tracks := m.fill(b.hours)
	if len(tracks) == 0 {
		return nil, nil
	}
	path := m.e.fileFor(b.at)
	err := writeMade(path, b, tracks)
	if err != nil && strings.Contains(filepath.Base(path), ":") {
		err = writeMade(filepath.Join(m.e.folder, strings.ReplaceAll(filepath.Base(path), ":", "-")), b, tracks)
	}
	return tracks, err
}

// pace is how often something is said that takes a while.
type pace struct {
	every time.Duration
	last  time.Time
}

func newPace(every time.Duration) *pace { return &pace{every, time.Now()} }

func (p *pace) due() bool {
	if time.Since(p.last) <= p.every {
		return false
	}
	p.last = time.Now()
	return true
}

// failures are songs that could not be read.
type failures struct {
	names []string
	why   string // of the first one, or why there is nothing at all
}

func (f *failures) add(path string) {
	f.names = append(f.names, fileTitle(path))
	if f.why == "" {
		if _, err := os.Stat(path); err != nil {
			f.why = reason(err)
		} else {
			f.why = "no-sound"
		}
	}
}

// some is enough of the names to begin looking for what is wrong.
func (f *failures) some() []string { return f.names[:min(len(f.names), 3)] }

func (m *maker) failed() (f failures) {
	for _, path := range slices.Sorted(maps.Keys(m.bad)) {
		f.add(path)
	}
	if !slices.ContainsFunc(m.pools, func(p *pool) bool { return len(p.songs) > 0 }) {
		f.why = "no-songs"
	}
	return f
}

// load gives the songs of a playlist as it is now: the person may have changed
// it. Without one it is made. far is called to say how many have been read.
func (b block) load(l Library, overlap float64, far func(n, of int)) (lines []*Line, f failures) {
	if b.missing() {
		m := newMaker(b.e, l, overlap)
		tracks, _ := m.write(b) // Without a file it still plays.
		for _, t := range tracks {
			lines = append(lines, &Line{Track: *t})
		}
		return lines, m.failed()
	}
	tracks, err := l.playlist(b.e.fileFor(b.at))
	var paths []string
	for _, t := range tracks {
		if !t.isBreak() {
			paths = append(paths, t.Path)
		}
	}
	if err != nil {
		f.why = reason(err)
	} else if !slices.ContainsFunc(paths, func(p string) bool { return !isPlace(p) }) {
		f.why = "no-songs"
	}
	const part = 16
	for at := 0; at < len(paths); at += part {
		if at > 0 {
			far(at, len(paths))
		}
		some := paths[at:min(at+part, len(paths))]
		for i, t := range ProbeAll(some) {
			if t == nil {
				f.add(some[i])
				continue
			}
			lines = append(lines, &Line{Track: *t})
		}
	}
	return lines, f
}

// after leaves out the songs that would be over when so much time has gone.
// A recording that would have started starts now.
func after(lines []*Line, gone time.Duration) []*Line {
	var places []*Line
	over := gone.Seconds()
	for len(lines) > 1 {
		if l := lines[0]; l.Record != nil {
			places = append(places, l)
		} else if over < l.Length || l.Length <= 0 {
			break
		} else {
			over -= l.Length
		}
		lines = lines[1:]
	}
	return append(places, lines...)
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
		var need []block
		wanted := map[string]bool{}
		first := topOf(now)
		until := first.Add((hoursAhead + 1) * time.Hour)
		if b := blockAt(all, first); resume && b.e != nil && b.missing() {
			need = append(need, b)
		}
		for at := first.Add(time.Hour); at.Before(until); at = at.Add(time.Hour) {
			if !starts(all, at) {
				continue
			}
			if b := blockAt(all, at); b.missing() {
				need = append(need, b)
			} else {
				wanted[b.e.fileFor(at)] = true
			}
		}
		if len(need) > 0 {
			s.post <- func() { s.tell(Note{What: "generating", Of: len(need)}) }
		}
		makers, empty, n, read, say := map[*Entry]*maker{}, map[*Entry]bool{}, 0, 0, newPace(s.sayEvery)
		var trouble error
		for i, h := range need {
			if s.makeNumber.Load() != mine {
				break
			}
			far := func() {
				if say.due() {
					note := Note{What: "generating", Count: i, Of: len(need), Songs: read}
					s.post <- func() { s.tell(note) }
				}
			}
			if i > 0 {
				far()
			}
			if empty[h.e] {
				continue
			}
			if makers[h.e] == nil {
				found, l := 0, l
				l.step = func(sound bool) bool {
					if sound {
						found++
					}
					if say.due() {
						note := Note{What: "scanning", Entry: h.e.Name, Count: found}
						s.post <- func() { s.tell(note) }
					}
					return s.makeNumber.Load() == mine
				}
				m := newMaker(h.e, l, overlap)
				if s.makeNumber.Load() != mine {
					break // It may not have seen everything.
				}
				makers[h.e] = m
			}
			makers[h.e].read = func() { read++; far() }
			var tracks []*Track
			if tracks, trouble = makers[h.e].write(h); trouble != nil {
				break
			}
			if len(tracks) == 0 {
				empty[h.e] = true
				why := makers[h.e].failed().why
				s.post <- func() { s.tell(Note{What: "schedule-empty", Entry: h.e.Name, Why: why, Urgent: true}) }
				continue
			}
			wanted[h.e.fileFor(h.at)] = true
			n++
		}
		stopped := s.makeNumber.Load() != mine
		if !stopped {
			cleanUp(root, now, days, wanted)
		}
		var bad failures
		for _, e := range all {
			if m := makers[e]; m != nil {
				f := m.failed()
				bad.names = append(bad.names, f.names...)
			}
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
				s.tell(Note{What: "generated", Count: n, At: until, Bad: len(bad.names), Names: bad.some()})
			}
			if resume && stopped {
				s.resume = true
			} else if resume && !s.set.ScheduleOff {
				s.resumeHour()
			}
		}
	})
}

// resumeHour goes into the playlist that is running, where it would be by now.
func (s *Show) resumeHour() {
	now := s.now()
	b := blockAt(s.rotations(), topOf(now))
	if b.e == nil {
		s.trouble = nil
		return
	}
	s.loadHour(b, now, s.trouble == nil)
}

// loadHour loads a playlist beside the loop. aloud is whether that is said.
func (s *Show) loadHour(b block, now time.Time, aloud bool) {
	l, overlap := s.library(), s.set.Overlap
	s.loading = true
	mine := s.makeNumber.Load()
	s.later(func() func() {
		lines, bad := b.load(l, overlap, s.loadTold(b, aloud))
		lines = after(lines, now.Sub(b.at))
		return func() {
			s.loading = false
			if s.set.ScheduleOff || s.entry(b.e.ID) == nil {
				return
			}
			if s.makeNumber.Load() != mine { // The schedule was changed meanwhile.
				s.resumeHour()
				return
			}
			s.keepTurn(b.e)
			s.saveSchedule()
			s.hourLoaded(b, lines, bad, topOf(now))
		}
	})
}

// loadTold says that a playlist is loaded, and during a long one how far it is.
// It gives what is called from beside the loop.
func (s *Show) loadTold(b block, aloud bool) func(n, of int) {
	if !aloud {
		return func(int, int) {}
	}
	note := Note{What: "loading", Entry: b.e.Name, File: hourName(b.at)}
	s.post <- func() { s.tell(note) }
	said := time.Now()
	return func(n, of int) {
		if time.Since(said) > s.sayEvery {
			said = time.Now()
			far := note
			far.Count, far.Of = n, of
			s.post <- func() { s.tell(far) }
		}
	}
}

// trouble is a playlist of which nothing could be loaded.
type trouble struct{ since, next time.Time }

// hourLoaded brings a playlist into the running order. When there is nothing in
// it, it is tried again for a while, as a drive or a network folder can come
// late. Then the schedule is switched off, so that the person can look what is
// wrong. What is in the running order plays on.
func (s *Show) hourLoaded(b block, lines []*Line, bad failures, due time.Time) {
	if songsIn(lines) > 0 {
		s.trouble, s.hourOf = nil, b.e.ID
		s.bring(b.e, lines, due, &b, bad)
		return
	}
	now := s.now()
	n := Note{What: "load-failed", Entry: b.e.Name, File: hourName(b.at), Why: bad.why, Bad: len(bad.names),
		Names: bad.some(), Urgent: true}
	if s.trouble == nil {
		s.trouble = &trouble{since: now}
		s.tell(n)
	}
	s.trouble.next = now.Add(loadAgain)
	if now.Sub(s.trouble.since) < loadFor {
		return
	}
	s.switchSchedule(false)
	n.What = "schedule-stopped"
	s.tell(n)
}

func (s *Show) switchSchedule(on bool) {
	s.set.ScheduleOff = !on
	s.newSet, s.newSchedule = true, true
	s.saveSettings()
	s.scheduleSeen = s.now()
	s.makeNumber.Add(1)
	s.trouble, s.hourOf = nil, 0
}

// startSchedule is for when the program was started with the computer: what the
// schedule has for this hour begins, as if it had been on all the time. It does
// nothing while the schedule is switched off, or when something plays already.
func (s *Show) startSchedule() reply {
	if !s.scheduled() {
		return reply{"ok": true, "on": false}
	}
	if s.cur == nil {
		s.automatic, s.newAir, s.keep = true, true, true
		s.makeAgain, s.resume = true, true
	}
	a := reply{"ok": true, "on": true}
	s.connectSchedule(a)
	return a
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
	s.switchSchedule(on)
	a := reply{"ok": true}
	if on {
		s.makeAgain, s.resume = true, true
		s.connectSchedule(a)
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
