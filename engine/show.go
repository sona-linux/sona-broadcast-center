package main

import (
	"errors"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

const (
	JingleKeys   = 24               // F1 to F12, and the same with Control
	armAhead     = 12.0             // seconds before its start that the next song is got ready
	aloneFor     = 60 * time.Second // with no window and nothing on the air, the engine ends
	micAloneFor  = 3 * time.Second  // with no window, an open microphone is closed
	quietFor     = 5 * time.Second  // silence after a song, before it is said
	lookEvery    = 15 * time.Second // how often files that were missing are looked for
	undoSteps    = 50
	notesKept    = 500
	jingleFade   = 0.2
	silentAfter  = 3 * time.Second // an open microphone that gives nothing for so long is told
	silentBelow  = 0.0001
	micRetryTime = 15 * time.Second
)

// Line is one line of the running order.
type Line struct {
	ID int64 `json:"id"`
	Track
	State   string    `json:"state,omitempty"` // "", "air" or "played"
	At      time.Time `json:"at,omitzero"`     // when it last went on the air
	Missing bool      `json:"missing,omitempty"`
	Hour    bool      `json:"hour,omitempty"` // from the playlist of an hour: see hours.go
	due     time.Time // when the schedule wanted it
}

// Playing is a line and the voice that plays it.
type Playing struct {
	line  *Line
	voice *Voice
	out   float64 // where its sound ends, in seconds; 0 while that is not known
	parts Parts
}

// Listening is what the person hears ahead of the show, alone.
type Listening struct {
	Track
	Line  int64 `json:"line,omitempty"`
	Key   int   `json:"key,omitempty"`
	voice *Voice
	parts Parts
}

// Jingle is what is on one of the jingle keys.
type Jingle struct {
	Key int `json:"key"`
	Track
	Missing bool `json:"missing,omitempty"`

	sound []float32 // the whole of a short one, so that it starts at once
	file  os.FileInfo
}

// Note is something that happened. The window finds the words for it.
type Note struct {
	N       int64     `json:"n"`
	Time    time.Time `json:"time"`
	What    string    `json:"what"`
	Urgent  bool      `json:"urgent,omitempty"`
	Track   *Track    `json:"track,omitempty"`
	Next    *Track    `json:"next,omitempty"`
	Key     int       `json:"key,omitempty"`
	Seconds float64   `json:"seconds,omitempty"`
	Output  string    `json:"output,omitempty"`
	Station string    `json:"station,omitempty"`
	File    string    `json:"file,omitempty"`
	Entry   string    `json:"entry,omitempty"` // the name of a line of the schedule
	Count   int       `json:"count,omitempty"`
	Of      int       `json:"of,omitempty"`
	Gone    int       `json:"gone,omitempty"`
	Songs   int       `json:"songs,omitempty"` // that were read so far
	Bad     int       `json:"bad,omitempty"`   // songs that could not be read,
	Names   []string  `json:"names,omitempty"` // and some of them
	At      time.Time `json:"at,omitzero"`
	Still   bool      `json:"still,omitempty"` // another station has the show
	Why     string    `json:"why,omitempty"`
}

// before is the running order as it was before a change, to undo it.
type before struct {
	what  string
	lines []*Line
	pos   int
}

// Show owns everything about the show. All of it runs on one loop (Run), so
// nothing here needs a lock.
type Show struct {
	settingsFile, keptFile, passwordFile, scheduleFile string

	set   Settings
	mix   *Mixer
	now   func() time.Time
	post  chan func()
	aside func(work func()) // does slow work beside the loop
	over  bool

	lines     []*Line
	pos       int // the line that plays next; a line on the air is the one before it
	lastID    int64
	automatic bool
	undo      []before
	nextSeen  *Line // the next line that was last looked for on the disk
	looking   bool
	looked    time.Time

	cur, armed *Playing
	armAt      int64 // when the armed one starts, in frames of the one on the air
	armFade    float64
	jingles    map[int]*Jingle
	ringing    map[int]*Voice
	listening  *Listening

	micOn                         bool
	micSince, micTold, micRetried time.Time
	micQuiet                      bool // it was already said that only silence comes from it
	micAgain                      bool // it stopped, and was opened once more

	progress struct { // the last progress beep
		at    time.Time
		voice *Voice
		place float64 // in the song
	}
	endTold    *Voice    // the song whose end was already announced
	quietSince time.Time // since when nothing followed the last song
	outputs    map[string]*retry

	streams    map[int64]*Stream // the ways to the stations, while the person wants to be on the air
	passwords  map[string]string
	retryFirst time.Duration // how soon a station that is gone is tried again
	titles     atomic.Int64  // goes up with each title, so that an old one is given up
	newStream  bool

	recorder  *Recorder      // while a recording runs
	finishing sync.WaitGroup // recordings whose end is being written

	schedule     []*Entry  // by the time of the day
	scheduleSeen time.Time // until when it was looked at
	newSchedule  bool

	playlistFolder string       // where the playlists of the hours are
	making         bool         // playlists are being made
	makeAgain      bool         // look whether there are others to make
	makeNumber     atomic.Int64 // goes up when what is being made is not wanted any more
	madeUntil      time.Time
	lastHour       time.Time     // the last one that came into the running order
	hourOf         int64         // the rotation whose playlist came last
	loading        bool          // a playlist is being loaded
	trouble        *trouble      // one that could not be
	resume         bool          // go into the hour that is running
	sayEvery       time.Duration // how often it is said how far it has come

	watched  map[int64]*watched // the folders of the rotations, by entry
	scanning bool               // they are being read
	scanned  time.Time
	scanWait time.Duration
	quiet    time.Duration // how long a new file has to be as it is

	notes                                []Note
	windows                              map[*client]bool
	aloneSince                           time.Time
	newOrder, newAir, newJingles, newSet bool
	airSent                              time.Time
	keep                                 bool // the show has to be written to the disk
	kept                                 time.Time
	keepFailed                           bool
}

func NewShow(mix *Mixer, settingsFile, keptFile string) *Show {
	return &Show{
		settingsFile: settingsFile, keptFile: keptFile,
		passwordFile:   filepath.Join(filepath.Dir(settingsFile), "station-password.json"),
		scheduleFile:   filepath.Join(filepath.Dir(settingsFile), "schedule.json"),
		playlistFolder: usualPlaylistFolder(), makeAgain: true, sayEvery: sayEvery, quiet: quiet,
		set: defaults(), mix: mix, now: time.Now, automatic: true,
		post: make(chan func(), 64), aside: func(work func()) { go work() },
		jingles: map[int]*Jingle{}, ringing: map[int]*Voice{},
		outputs: map[string]*retry{"monitor": {}, "cue": {}, "program": {}},
		windows: map[*client]bool{}, retryFirst: retryFirst,
		streams: map[int64]*Stream{}, passwords: map[string]string{},
	}
}

// Load brings back the settings, and the running order as it was.
func (s *Show) Load() {
	var kept secret
	for _, f := range []struct {
		path string
		into any
	}{{s.settingsFile, &s.set}, {s.keptFile, &Kept{}}, {s.passwordFile, &kept}} {
		aside, err := readJSON(f.path, f.into)
		if k, ok := f.into.(*Kept); ok && err == nil && aside == "" && k.Lines != nil {
			s.lines, s.automatic = k.Lines, k.Automatic
			s.pos = min(max(k.Position, 0), len(s.lines))
		}
		switch {
		case aside != "":
			s.tell(Note{What: "unreadable-settings", Why: aside, Urgent: true})
		case err != nil:
			s.tell(Note{What: "unreadable-settings", Why: err.Error(), Urgent: true})
		}
	}
	if kept.Passwords != nil {
		s.passwords = kept.Passwords
	}
	if len(s.notes) > 0 && s.set.Jingles == nil {
		s.set = defaults()
	}
	s.takeOldStation(kept.Password)
	s.loadSchedule()
	s.set.tidy()
	for _, l := range s.lines {
		l.ID = s.newID()
		if l.State == "air" {
			l.State = "played"
		}
	}
	s.lookAgain()
	for k, path := range s.set.Jingles {
		if key, err := strconv.Atoi(k); err == nil && key >= 1 && key <= JingleKeys {
			s.loadJingle(key, path)
		}
	}
	s.mix.SetLevels(float32(s.set.UnderVoice/100), s.set.HearMic)
	s.mix.Mute(s.set.Muted)
}

func (s *Show) newID() int64 {
	s.lastID++
	return s.lastID
}

// later does slow work beside the loop, and what follows from it on the loop.
func (s *Show) later(work func() (then func())) {
	s.aside(func() {
		then := work()
		s.post <- then
	})
}

// Run is the loop everything happens on.
func (s *Show) Run() {
	go s.mix.Run()
	s.aloneSince = s.now()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for !s.over {
		select {
		case f := <-s.post:
			f()
		case <-s.mix.news:
			s.heard()
		case <-tick.C:
			s.tick()
		}
		s.flush()
	}
	last := slices.Collect(maps.Values(s.streams))
	s.leaveAir()
	s.recordStop()
	enough := time.After(3 * time.Second)
	for _, x := range last {
		select {
		case <-x.done:
		case <-enough:
		}
	}
	s.finishing.Wait() // ffmpeg gets recordEnding for it, and no more.
	s.save()
	s.mix.Shutdown()
}

// tell notes that something happened. What is urgent also beeps, for the
// person only.
func (s *Show) tell(n Note) {
	n.Time = s.now()
	n.N = 1
	if len(s.notes) > 0 {
		n.N = s.notes[len(s.notes)-1].N + 1
	}
	if len(s.notes) == notesKept {
		s.notes = slices.Delete(s.notes, 0, 1)
	}
	s.notes = append(s.notes, n)
	if n.Urgent && n.What != "ends-soon" { // that one has a beep of its own
		s.mix.Add(NewTones(90, 880, 660))
	}
	for c := range s.windows {
		c.send(struct {
			Event string `json:"event"`
			Note
		}{"note", n})
	}
}

// ----- the running order -----

func (s *Show) index(l *Line) int { return slices.Index(s.lines, l) }

func (s *Show) find(id int64) *Line {
	for _, l := range s.lines {
		if l.ID == id {
			return l
		}
	}
	return nil
}

// upNext is the line that plays next, or nil.
func (s *Show) upNext() *Line {
	if s.pos < len(s.lines) {
		return s.lines[s.pos]
	}
	return nil
}

func (s *Show) nextTrack() *Track {
	if l := s.following(); l != nil {
		return &l.Track
	}
	return nil
}

// following is the song or the talk break that comes next. Places where a
// recording starts are passed on the way to it.
func (s *Show) following() *Line {
	for _, l := range s.lines[s.pos:] {
		if l.Record == nil {
			return l
		}
	}
	return nil
}

// ordered is called after every change of the running order.
func (s *Show) ordered() { s.newOrder, s.newAir, s.keep = true, true, true }

func (s *Show) remember(what string) {
	s.undo = append(s.undo, before{what, slices.Clone(s.lines), s.pos})
	if len(s.undo) > undoSteps {
		s.undo = slices.Delete(s.undo, 0, 1)
	}
}

// insert puts new lines after a line. What has played stays before the line on
// the air, so new lines never go in there: they would not be heard.
func (s *Show) insert(after *Line, tracks []*Line) {
	at := len(s.lines)
	if i := s.index(after); after != nil && i >= 0 {
		at = i + 1
	}
	at = max(at, s.pos)
	for _, l := range tracks {
		l.ID = s.newID()
	}
	s.lines = slices.Insert(s.lines, at, tracks...)
	s.ordered()
}

var (
	errOnAir = errors.New("on-air") // the line is on the air
	errEdge  = errors.New("edge")   // it can't go further
)

// move puts a line at another place. Nothing goes above the song on the air:
// it would not be heard. A line that has played plays again when it is moved
// down below it.
func (s *Show) move(l *Line, to int) error {
	from := s.index(l)
	if s.cur != nil && s.cur.line == l {
		return errOnAir
	}
	pos := s.pos
	if from < pos {
		pos-- // It is taken out above, and everything moves up.
	}
	if to < 0 || to >= len(s.lines) || (from >= s.pos && to < pos) || (to == from && (from >= s.pos || to < pos)) {
		return errEdge
	}
	s.remember("move")
	s.lines, s.pos = slices.Delete(s.lines, from, from+1), pos
	s.lines = slices.Insert(s.lines, to, l)
	if to < s.pos {
		s.pos++
	} else {
		l.State = ""
	}
	s.ordered()
	return nil
}

// place puts some lines, in the order they have, right after another line, or
// first of all that is still to come when after is nil. This is what cutting
// and pasting does. A line that has played plays again.
func (s *Show) place(lines []*Line, after *Line) error {
	if s.cur != nil && slices.Contains(lines, s.cur.line) {
		return errOnAir
	}
	taken := func(l *Line) bool { return slices.Contains(lines, l) }
	// Pasted after one of them: after what stands before it, then.
	i := s.index(after)
	for i >= 0 && taken(s.lines[i]) {
		i--
	}
	var rest, moved []*Line
	at, pos := 0, 0
	for n, l := range s.lines {
		if taken(l) {
			moved = append(moved, l)
			continue
		}
		rest = append(rest, l)
		if n <= i {
			at = len(rest)
		}
		if n < s.pos {
			pos = len(rest)
		}
	}
	at = max(at, pos)
	now := slices.Insert(slices.Clone(rest), at, moved...)
	if pos == s.pos && slices.Equal(now, s.lines) {
		return errEdge // They are there already.
	}
	s.remember("move")
	for _, l := range moved {
		l.State = ""
	}
	s.lines, s.pos = now, pos
	s.ordered()
	return nil
}

func (s *Show) remove(lines []*Line) error {
	for _, l := range lines {
		if s.cur != nil && s.cur.line == l {
			return errOnAir
		}
	}
	s.remember("remove")
	for _, l := range lines {
		if i := s.index(l); i >= 0 {
			s.lines = slices.Delete(s.lines, i, i+1)
			if i < s.pos {
				s.pos--
			}
		}
	}
	s.ordered()
	return nil
}

// clearRest takes away every line but the one on the air.
func (s *Show) clearRest() {
	s.lines, s.pos = nil, 0
	if s.cur != nil {
		s.lines, s.pos = []*Line{s.cur.line}, 1
	}
	s.ordered()
}

// takeBack undoes the last change. What has gone on the air since then stays
// where it is: only what is still to come is as it was.
func (s *Show) takeBack() (what string, ok bool) {
	if len(s.undo) == 0 {
		return "", false
	}
	was := s.undo[len(s.undo)-1]
	s.undo = s.undo[:len(s.undo)-1]
	past := slices.Clone(was.lines[:was.pos])
	for _, l := range s.lines[:s.pos] {
		if !slices.Contains(past, l) {
			past = append(past, l)
		}
	}
	lines := past
	for _, l := range was.lines[was.pos:] {
		if !slices.Contains(past, l) {
			lines = append(lines, l)
		}
	}
	s.lines, s.pos = lines, len(past)
	s.ordered()
	return was.what, true
}

// lookAgain checks in the background which files are there, and reads those
// that were not and now are (a drive that was plugged in).
func (s *Show) lookAgain() {
	if s.looking {
		return
	}
	s.looking = true
	type found struct {
		l *Line
		t *Track
	}
	lines := slices.Clone(s.lines)
	paths := make([]string, len(lines))
	was := make([]bool, len(lines))
	for i, l := range lines {
		paths[i], was[i] = l.Path, l.Missing
	}
	s.later(func() func() {
		var changed []found
		for i, l := range lines {
			if paths[i] == "" || isPlace(paths[i]) {
				continue // No song.
			}
			_, err := os.Stat(paths[i])
			if err != nil && !was[i] {
				changed = append(changed, found{l, nil})
			} else if err == nil && was[i] {
				if t, err := Probe(paths[i]); err == nil {
					changed = append(changed, found{l, t})
				}
			}
		}
		return func() {
			s.looking, s.looked = false, s.now()
			for _, f := range changed {
				f.l.Missing = f.t == nil
				if f.t != nil {
					f.l.Track = *f.t
				}
				s.newOrder, s.keep = true, true
			}
		}
	})
}

// ----- playing -----

// play puts a line on the air now. What was there goes.
func (s *Show) play(l *Line) error {
	if l.isBreak() {
		s.takeBreak(l)
		return nil
	}
	v, err := openTrack(&l.Track, 0, BusAir)
	if err != nil {
		return err
	}
	s.disarm()
	if s.cur != nil {
		s.mix.Fade(s.cur.voice, s.set.Fade)
		s.cur.line.State = "played"
		s.cur = nil
	}
	s.recordPassed(l)
	s.mix.Add(v)
	s.onAir(&Playing{line: l, voice: v})
	return nil
}

func openTrack(t *Track, from float64, bus Bus) (*Voice, error) {
	if t.isBreak() {
		return nil, errBreak
	} else if t.Record != nil {
		if t.Record.Stop {
			return nil, errStop
		}
		return nil, errPlace
	}
	if st, err := os.Stat(t.Path); err != nil {
		return nil, err
	} else if !st.Mode().IsRegular() {
		return nil, errNoSound
	}
	return NewFileVoice(t.Path, from, bus)
}

func (s *Show) onAir(p *Playing) {
	s.cur = p
	p.line.State, p.line.At, p.line.Missing = "air", s.now(), false
	s.pos = s.index(p.line) + 1
	s.quietSince = time.Time{}
	if s.listening != nil && s.listening.Line == p.line.ID {
		s.listenStop() // It is on the air now: once is enough.
	}
	s.ordered()
	s.tell(Note{What: "started", Track: &p.line.Track, Next: s.nextTrack()})
	s.titleNow()
	s.findParts(p.line.Track, func(marks []Mark) { p.parts.marks = marks })
	path, length := p.line.Path, p.line.Length
	if length == 0 {
		return
	}
	s.later(func() func() {
		out := soundEnd(path, length)
		return func() { p.out = out }
	})
}

var (
	errBreak = errors.New("talk-break")  // there is nothing to hear in it
	errPlace = errors.New("record-here") // nor in these
	errStop  = errors.New("record-stops-here")
)

// talkFor is how long a talk break may be silent, with the microphone closed,
// before it is said.
const talkFor = 30 * time.Second

func (s *Show) endSong() {
	s.disarm()
	if s.cur != nil {
		s.mix.Fade(s.cur.voice, s.set.Fade)
		s.cur.line.State = "played"
		s.cur = nil
	}
	s.quietSince = time.Time{}
	s.ordered()
}

// talk is the one key for a whole talk break. The first time the music goes and
// the microphone opens; the second time it closes and the next song starts.
func (s *Show) talk() (talking bool, err error) {
	if s.micOn && s.cur == nil {
		if err := s.setMic(false); err != nil {
			return true, err
		}
		s.next(true)
		return false, nil
	}
	if err := s.setMic(true); err != nil {
		return false, err // Then the music stays.
	}
	s.endSong()
	s.mark(talkTitle, "", s.mix.Now())
	return true, nil
}

// takeBreak lets the person talk. What was on the air goes, and nothing follows
// until they want it.
func (s *Show) takeBreak(l *Line) {
	s.endSong()
	s.recordPassed(l)
	s.mark(talkTitle, "", s.mix.Now())
	l.State, l.At = "played", s.now()
	s.pos = s.index(l) + 1
	s.quietSince = time.Time{}
	if !s.micOn {
		s.quietSince = s.now().Add(talkFor - quietFor)
	}
	s.ordered()
	s.tell(Note{What: "talk-break", Next: s.nextTrack()})
}

// next puts the next line on the air. Those that can't be played are left out,
// and that is said. When nothing plays and the person asks for the next one,
// they are done talking: talk breaks are passed over then. Not one behind a
// place where a recording starts: what they say there belongs into it.
func (s *Show) next(byHand bool) bool {
	passing := byHand && s.cur == nil
	for l := s.following(); l != nil; l = s.following() {
		if l != s.upNext() {
			passing = false
		}
		if l.isBreak() && passing {
			l.State, l.At = "played", s.now()
			s.pos++
			s.ordered()
			continue
		}
		err := s.play(l)
		if err == nil {
			return true
		}
		s.recordPassed(l)
		s.leaveOut(l, err)
	}
	if s.cur == nil {
		s.stopHere()
	}
	return false
}

// goesOn is whether anything is left when the person is done talking: a song, a
// talk break that is to be recorded, or the end of the recording.
func (s *Show) goesOn() bool {
	place := false
	for _, l := range s.lines[s.pos:] {
		if l.isSong() || place && l.isBreak() || s.recorder != nil && l.Record != nil && l.Record.Stop {
			return true
		}
		place = place || l.Record != nil
	}
	return false
}

func (s *Show) leaveOut(l *Line, err error) {
	l.Missing = true
	s.pos = s.index(l) + 1
	s.ordered()
	s.tell(Note{What: "left-out", Track: &l.Track, Why: reason(err), Urgent: true})
}

// reason is why a file can't be played, as a word for the window.
func reason(err error) string {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "missing"
	case errors.Is(err, os.ErrPermission):
		return "permission"
	case errors.Is(err, errNoSound):
		return "no-sound"
	}
	return err.Error()
}

// stop takes everything but the microphone off the air.
func (s *Show) stop(fade float64) bool {
	was := s.cur != nil || len(s.ringing) > 0
	s.disarm()
	s.mix.StopAir(fade)
	if s.cur != nil {
		s.cur.line.State = "played"
		s.cur = nil
	}
	clear(s.ringing)
	s.quietSince = time.Time{}
	s.ordered()
	return was
}

func (s *Show) disarm() {
	if s.armed == nil {
		return
	}
	if s.cur == nil || !s.mix.Disarm(s.cur.voice, s.armed.voice) {
		s.mix.Fade(s.armed.voice, 0) // The mixer started it at this very moment.
	}
	s.armed.voice.Close()
	s.armed = nil
}

// left is how long the song on the air still has, in seconds. known is false
// when its file does not say how long it is.
func (s *Show) left() (secs float64, known bool) {
	if s.cur == nil {
		return 0, false
	}
	end := s.cur.line.Length
	if s.cur.out > 0 {
		end = s.cur.out
	}
	return max(end-s.cur.voice.Position(), 0), end > 0
}

// arm gets the next song ready a little before it is wanted. It is worked out
// anew each time, so a change of the running order counts until the last
// moment.
func (s *Show) arm() {
	var want *Line
	left, known := s.left()
	if s.automatic && s.cur != nil && (left-s.set.Overlap <= armAhead || !known) {
		want = s.upNext()
	}
	if want != nil && !want.isSong() {
		want = nil // This song ends. Then the person talks, or a recording starts.
	}
	if s.armed != nil && s.armed.line != want {
		s.disarm()
	}
	if want == nil {
		return
	}
	// The next song starts when the sound of this one has died away, or
	// earlier by the overlap. While that is not known, its end counts.
	at, fade := int64(math.MaxInt64), -1.0
	if s.cur.out > 0 {
		at = int64((s.cur.out - s.set.Overlap) * Rate)
		if s.set.Overlap > 0 {
			fade = s.set.Overlap
		}
	}
	if s.armed != nil {
		if s.armAt == at && s.armFade == fade || !s.mix.Disarm(s.cur.voice, s.armed.voice) {
			return // As it should be, or it has just started.
		}
	} else {
		v, err := openTrack(&want.Track, 0, BusAir)
		if err != nil {
			s.leaveOut(want, err)
			return
		}
		s.armed = &Playing{line: want, voice: v}
	}
	s.armAt, s.armFade = at, fade
	if !s.mix.Arm(s.cur.voice, s.armed.voice, at, fade) {
		s.armed.voice.Close() // This one has just ended. Its end starts the next.
		s.armed = nil
	}
}

// heard deals with what the mixer says.
func (s *Show) heard() {
	events, outputs := s.mix.Take()
	for _, e := range events {
		if e.Kind == EvStarted {
			s.started(e.Voice)
		} else {
			s.ended(e.Voice)
		}
	}
	for _, name := range outputs {
		s.outputs[name].lost(s, name)
	}
}

func (s *Show) started(v *Voice) {
	defer func() {
		if s.cur != nil && s.cur.voice == v {
			t := &s.cur.line.Track
			s.mark(t.Title, t.Artist, s.mix.StartOf(v))
		}
	}()
	if s.armed != nil && s.armed.voice == v {
		p := s.armed
		s.armed = nil
		if s.cur != nil {
			s.cur.line.State = "played"
		}
		s.onAir(p)
	}
}

func (s *Show) ended(v *Voice) {
	for key, r := range s.ringing {
		if r == v {
			delete(s.ringing, key)
			s.newAir = true
		}
	}
	if s.listening != nil && s.listening.voice == v {
		s.listenStop()
		s.tell(Note{What: "listen-over"})
	}
	if s.cur == nil || s.cur.voice != v || s.armed != nil {
		return // Not the song on the air, or the next one has already started.
	}
	l := s.cur.line
	l.State = "played"
	s.cur = nil
	s.ordered()
	if v.played.Load() == 0 {
		s.leaveOut(l, errNoSound)
	}
	s.stopHere()
	if following := s.following(); following != nil && (s.automatic || following.isBreak()) && s.next(false) {
		return
	}
	s.quietSince = s.now()
	s.tell(Note{What: "finished", Track: &l.Track, Next: s.nextTrack()})
}

// ----- jingles -----

const jingleInMemory = 20.0 // seconds; a longer one is read while it plays

func (s *Show) loadJingle(key int, path string) {
	j := &Jingle{Key: key, Track: Track{Path: path, Title: fileTitle(path)}}
	s.jingles[key] = j
	s.newJingles = true
	s.later(func() func() {
		st, _ := os.Stat(path)
		t, err := Probe(path)
		var sound []float32
		if err == nil && t.Length > 0 && t.Length <= jingleInMemory {
			sound, _ = readAll(path, 0)
		}
		return func() {
			if s.jingles[key] != j {
				return // Another one was put on this key meanwhile.
			}
			j.Missing, s.newJingles = err != nil, true
			if err == nil {
				j.Track, j.sound, j.file = *t, sound, st
			}
		}
	})
}

// press starts the jingle on a key, or stops it when it plays.
func (s *Show) press(key int) (started bool, err error) {
	j := s.jingles[key]
	if j == nil {
		return false, errEmpty
	}
	s.newAir = true
	if v := s.ringing[key]; v != nil {
		s.mix.Fade(v, jingleFade)
		delete(s.ringing, key)
		return false, nil
	}
	st, err := os.Stat(j.Path)
	if err != nil {
		j.Missing, s.newJingles = true, true
		return false, err
	}
	var v *Voice
	if j.sound != nil && st.Size() == j.file.Size() && st.ModTime().Equal(j.file.ModTime()) {
		v = NewMemoryVoice(j.sound, BusAir)
	} else {
		if v, err = NewFileVoice(j.Path, 0, BusAir); err != nil {
			return false, err
		}
		if j.sound != nil || j.Missing {
			s.loadJingle(key, j.Path) // The file is another one than before.
		}
	}
	s.mix.Add(v)
	s.ringing[key] = v
	s.quietSince = time.Time{}
	return true, nil
}

var errEmpty = errors.New("empty")

// ----- listening ahead -----

func (s *Show) listen(what Listening, from float64) error {
	if what.Length > 0 {
		from = min(from, what.Length-0.5)
	}
	v, err := openTrack(&what.Track, max(from, 0), BusCue)
	if err != nil {
		return err
	}
	s.listenStop()
	what.voice = v
	s.listening = &what
	if what.parts.marks == nil {
		now := s.listening
		s.findParts(now.Track, func(marks []Mark) {
			if s.listening != nil && s.listening.Path == now.Path {
				s.listening.parts.marks = marks
			}
		})
	}
	s.mix.Dim(s.set.HearOn == s.set.ListenOn)
	s.mix.Add(v)
	s.newAir = true
	return nil
}

func (s *Show) listenStop() bool {
	if s.listening == nil {
		return false
	}
	s.mix.Fade(s.listening.voice, 0.05)
	s.mix.Dim(false)
	s.listening, s.newAir = nil, true
	return true
}

// ----- the microphone -----

func (s *Show) setMic(on bool) error {
	if err := s.mix.SetMic(on, s.set.Microphone); err != nil {
		return err
	}
	s.micOn, s.newAir = on, true
	s.micSince, s.micTold, s.micRetried = s.now(), s.now(), time.Time{}
	s.micQuiet, s.micAgain = false, false
	s.quietSince = time.Time{}
	return nil
}

func (s *Show) closeMic(why string) {
	s.mix.DropMic()
	s.micOn, s.newAir = false, true
	s.tell(Note{What: why, Urgent: true})
}

// watchMic notices a microphone that is open and gives nothing, one whose
// device has gone, and one that nobody can close as there is no window.
func (s *Show) watchMic(now time.Time) {
	if !s.micOn {
		return
	}
	gives, over, peak := s.mix.MicState()
	switch {
	case over && (s.micRetried.IsZero() || now.Sub(s.micRetried) > micRetryTime):
		s.micRetried, s.micAgain = now, true
		if s.mix.SetMic(true, s.set.Microphone) != nil {
			s.closeMic("mic-lost")
		}
	case over:
		s.closeMic("mic-lost")
	case s.micAgain && gives:
		s.micAgain = false
		s.tell(Note{What: "mic-again", Urgent: true})
	case len(s.windows) == 0 && now.Sub(s.aloneSince) > micAloneFor:
		s.closeMic("mic-alone")
	case gives && !s.micQuiet && peak < silentBelow && now.Sub(s.micSince) > silentAfter:
		s.micQuiet = true
		s.tell(Note{What: "mic-silent", Urgent: true})
	case s.set.MicReminder > 0 && now.Sub(s.micTold).Seconds() >= s.set.MicReminder:
		s.micTold = now
		s.tell(Note{What: "mic-long", Seconds: now.Sub(s.micSince).Seconds(), Urgent: true})
	}
}

// ----- the outputs -----

// retry brings back an output whose device went away: after one second, then
// 2, 4, 8 and so on, at least once a minute. It is said once when it goes and
// once when it is back.
type retry struct {
	down        bool
	delay       time.Duration
	at, started time.Time
}

func (r *retry) lost(s *Show, name string) {
	if !r.down {
		r.down, r.delay = true, time.Second
		r.at = s.now().Add(r.delay)
		s.tell(Note{What: "output-lost", Output: name, Urgent: true})
	}
}

func (s *Show) output(name string) (o *output, device string, wanted bool) {
	switch name {
	case "monitor":
		return s.mix.Monitor, s.set.HearOn, true
	case "cue":
		return s.mix.Cue, s.set.ListenOn, true
	}
	return s.mix.Program, s.set.AlsoTo, s.set.AlsoTo != ""
}

func (s *Show) openOutput(name string) {
	o, device, wanted := s.output(name)
	r := s.outputs[name]
	*r = retry{started: s.now()}
	if !wanted {
		o.Shut()
	} else if o.Start(device) != nil {
		o.Shut()
		r.lost(s, name)
	}
}

func (s *Show) watchOutputs(now time.Time) {
	for name, r := range s.outputs {
		o, device, wanted := s.output(name)
		if !r.down || !wanted {
			continue
		}
		// A device that is gone lets us open it and fails a moment later, so
		// it has to hold for some seconds.
		if o.Open() {
			if now.Sub(r.started) > 4*time.Second {
				*r = retry{}
				s.tell(Note{What: "output-back", Output: name})
			}
		} else if !now.Before(r.at) {
			r.delay = min(r.delay*2, time.Minute)
			r.at, r.started = now.Add(r.delay), now
			o.Start(device)
		}
	}
}

// ----- all the time -----

func (s *Show) tick() {
	now := s.now()
	s.arm()
	s.watchMic(now)
	s.watchOutputs(now)
	s.watchStream(now)
	s.watchRecorder()
	s.watchParts()
	s.watchSchedule(now)
	s.warn(now)
	s.beepProgress(now)
	if l := s.following(); l != s.nextSeen {
		s.nextSeen = l
		if l != nil && l.isSong() && s.cur != nil {
			if _, err := os.Stat(l.Path); err != nil {
				l.Missing, s.newOrder = true, true
				s.tell(Note{What: "next-missing", Track: &l.Track, Urgent: true})
			}
		}
	}
	if now.Sub(s.looked) > lookEvery && slices.ContainsFunc(s.lines, func(l *Line) bool { return l.Missing }) {
		s.lookAgain()
	}
	if s.keep && now.Sub(s.kept) > time.Second {
		s.save()
	}
	idle := s.cur == nil && len(s.ringing) == 0 && !s.micOn && len(s.streams) == 0 && s.recorder == nil && !s.scheduled()
	if len(s.windows) == 0 && idle && now.Sub(s.aloneSince) > aloneFor {
		s.over = true
	}
}

// beepProgress lets the person hear that a song plays while they work in
// another window, or have closed this one. The beeps rise with the song. When
// nothing plays, or a song does not go on, there are none.
func (s *Show) beepProgress(now time.Time) {
	p := &s.progress
	if !s.set.ProgressBeeps || s.cur == nil {
		return
	}
	if since := now.Sub(p.at); since >= 0 && since < time.Duration(s.set.ProgressSeconds*float64(time.Second)) {
		return
	}
	for c := range s.windows {
		if c.front {
			return
		}
	}
	place := s.cur.voice.Position()
	if p.voice == s.cur.voice && place == p.place {
		return
	}
	p.at, p.voice, p.place = now, s.cur.voice, place
	s.mix.Add(NewBeep(50, progressPitch(place, s.cur.line.Length), 0.12))
}

// progressPitch rises by three octaves from the beginning of a song to its end.
// The end warning is two beeps of the same pitch, and louder.
func progressPitch(place, length float64) float64 {
	if length <= 0 {
		return 440
	}
	return 220 * math.Pow(2, 3*min(max(place/length, 0), 1))
}

// endBeep is the pitch of the two beeps before the end of a song.
const endBeep = 1000

// warn says what a person who runs a show has to know in time.
func (s *Show) warn(now time.Time) {
	if s.cur != nil && s.set.EndWarning > 0 && s.endTold != s.cur.voice {
		left, known := s.left()
		byHand := !s.automatic || s.micOn || s.following() == nil || s.following().isBreak()
		if known && left <= s.set.EndWarning && s.cur.line.Length > s.set.EndWarning+10 {
			s.endTold = s.cur.voice
			// Every song beeps; words only where the person has to do something.
			s.mix.Add(NewTones(90, endBeep, 0, endBeep))
			if !byHand {
				return
			}
			s.tell(Note{What: "ends-soon", Seconds: left, Next: s.nextTrack(), Urgent: true})
		}
	}
	if !s.quietSince.IsZero() && now.Sub(s.quietSince) > quietFor {
		s.quietSince = time.Time{}
		s.tell(Note{What: "quiet", Next: s.nextTrack(), Urgent: true})
	}
}

func (s *Show) save() {
	s.keep, s.kept = false, s.now()
	err := writeJSON(s.keptFile, Kept{s.lines, s.pos, s.automatic})
	if err != nil && !s.keepFailed {
		s.tell(Note{What: "not-saved", Why: err.Error(), Urgent: true})
	}
	s.keepFailed = err != nil
}

func (s *Show) saveSettings() {
	if err := writeJSON(s.settingsFile, s.set); err != nil {
		s.tell(Note{What: "not-saved", Why: err.Error(), Urgent: true})
	}
}

// soundEnd is where the sound of a file has died away: from there on it is
// quieter than its loudest part by 30 decibels or more. Many songs have some
// seconds of silence at their end.
func soundEnd(path string, length float64) float64 {
	const window = Rate / 20 * Channels
	from := max(length-30, 0)
	sound, err := readAll(path, from)
	if err != nil || len(sound) < window {
		return 0
	}
	levels := make([]float64, len(sound)/window)
	loudest := 0.0
	for i := range levels {
		sum := 0.0
		for _, x := range sound[i*window : (i+1)*window] {
			sum += float64(x) * float64(x)
		}
		levels[i] = math.Sqrt(sum / window)
		loudest = max(loudest, levels[i])
	}
	end := from + float64(len(sound))/Channels/Rate
	for i := len(levels) - 1; i >= 0; i-- {
		if levels[i] > loudest*math.Pow(10, -30.0/20) {
			if i == len(levels)-1 {
				return end
			}
			return from + float64(i+1)*window/Channels/Rate
		}
	}
	return end
}
