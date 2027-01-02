package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Protocol goes up by one when the window and the engine would no longer
// understand each other.
const Protocol = 13

// The window talks to the engine over a socket, one line of JSON for each
// thing. It asks {"id": 1, "do": "next"} and is answered {"id": 1, "ok": true}
// or {"id": 1, "ok": false, "why": "end"}. After "hello" it is also told what
// happens, as {"event": "order" | "air" | "jingles" | "settings" | "stream" | "schedule" | "note"}.
type request struct {
	ID       int64           `json:"id"`
	Do       string          `json:"do"`
	Line     int64           `json:"line"`
	Lines    []int64         `json:"lines"`
	After    int64           `json:"after"`
	Before   int64           `json:"before"`
	Paths    []string        `json:"paths"`
	Path     string          `json:"path"`
	Key      int             `json:"key"`
	On       bool            `json:"on"`
	Now      bool            `json:"now"`
	By       float64         `json:"by"`
	From     float64         `json:"from"`
	Replace  bool            `json:"replace"`
	Settings json.RawMessage `json:"settings"`
	Password *string         `json:"password"`
	Station  int64           `json:"station"`
	Entry    int64           `json:"entry"`
}

type reply map[string]any

// client is a window that is connected.
type client struct {
	conn  net.Conn
	out   chan []byte
	front bool         // the person is in it
	scans atomic.Int64 // goes up when what it wanted to be scanned is not wanted any more
}

func (c *client) send(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	select {
	case c.out <- append(b, '\n'):
	default:
		c.conn.Close() // It has stopped reading. It can connect again.
	}
}

// Serve takes windows until the listener is closed.
func (s *Show) Serve(l net.Listener) {
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		c := &client{conn: conn, out: make(chan []byte, 256)}
		go c.write()
		go s.read(c)
	}
}

func (c *client) write() {
	for b := range c.out {
		if _, err := c.conn.Write(b); err != nil {
			c.conn.Close()
		}
	}
}

func (s *Show) read(c *client) {
	in := bufio.NewReader(c.conn)
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			break
		}
		var r request
		if err := json.Unmarshal(line, &r); err != nil {
			s.post <- func() { c.send(reply{"id": r.ID, "ok": false, "why": "not-understood", "detail": err.Error()}) }
			continue
		}
		s.post <- func() { s.do(c, &r) }
	}
	c.conn.Close()
	s.post <- func() {
		delete(s.windows, c)
		s.aloneSince = s.now()
		c.scans.Add(1)
		close(c.out)
		c.out = nil // An answer that took a while goes nowhere now.
	}
}

func refused(why string) reply { return reply{"ok": false, "why": why} }

func outcome(err error) reply {
	if err != nil {
		return refused(reason(err))
	}
	return reply{"ok": true}
}

// do carries out one request. Requests that take a while answer later.
func (s *Show) do(c *client, r *request) {
	answer := func(a reply) {
		a["id"] = r.ID
		c.send(a)
	}
	handler := requests[r.Do]
	if handler == nil {
		answer(refused("not-understood"))
		return
	}
	if a := handler(s, c, r, answer); a != nil {
		answer(a)
	}
}

// withLine is for requests about one line of the running order.
func withLine(f func(s *Show, l *Line, r *request) reply) func(*Show, *client, *request, func(reply)) reply {
	return func(s *Show, _ *client, r *request, _ func(reply)) reply {
		l := s.find(r.Line)
		if l == nil {
			return refused("gone")
		}
		return f(s, l, r)
	}
}

// withLines is for requests about several lines. Those that are gone are left out.
func withLines(f func(s *Show, lines []*Line, r *request) reply) func(*Show, *client, *request, func(reply)) reply {
	return func(s *Show, _ *client, r *request, _ func(reply)) reply {
		var lines []*Line
		for _, id := range r.Lines {
			if l := s.find(id); l != nil {
				lines = append(lines, l)
			}
		}
		if len(lines) == 0 {
			return refused("gone")
		}
		return f(s, lines, r)
	}
}

func withKey(f func(s *Show, r *request) reply) func(*Show, *client, *request, func(reply)) reply {
	return func(s *Show, _ *client, r *request, _ func(reply)) reply {
		if r.Key < 1 || r.Key > JingleKeys {
			return refused("no-such-key")
		}
		return f(s, r)
	}
}

func withStation(f func(s *Show, st *Station, r *request) reply) func(*Show, *client, *request, func(reply)) reply {
	return simple(func(s *Show, r *request) reply {
		st := s.station(r.Station)
		if st == nil {
			return refused("gone-station")
		}
		return f(s, st, r)
	})
}

func withEntry(f func(s *Show, e *Entry, r *request) reply) func(*Show, *client, *request, func(reply)) reply {
	return simple(func(s *Show, r *request) reply {
		e := s.entry(r.Entry)
		if e == nil {
			return refused("gone-entry")
		}
		return f(s, e, r)
	})
}

func simple(f func(s *Show, r *request) reply) func(*Show, *client, *request, func(reply)) reply {
	return func(s *Show, _ *client, r *request, _ func(reply)) reply { return f(s, r) }
}

var requests map[string]func(*Show, *client, *request, func(reply)) reply

func init() {
	requests = map[string]func(*Show, *client, *request, func(reply)) reply{
		"hello": func(s *Show, c *client, _ *request, _ func(reply)) reply {
			s.windows[c] = true
			return reply{"ok": true, "protocol": Protocol, "order": s.orderNow(), "air": s.airNow(),
				"jingles": s.jinglesNow(), "settings": s.set, "record_folder": usualRecordFolder(), "playlist_folder": s.playlistFolder, "stream": s.streamNow(), "schedule": s.scheduleNow(), "notes": s.notes}
		},
		"bye": func(s *Show, c *client, _ *request, _ func(reply)) reply {
			delete(s.windows, c) // The show goes on without a window, as the person wants.
			s.aloneSince = s.now()
			return reply{"ok": true}
		},
		// Whether the person is in this window: then there are no progress beeps.
		"front": func(s *Show, c *client, r *request, _ func(reply)) reply {
			c.front = r.On
			return reply{"ok": true}
		},
		"quit": simple(func(s *Show, _ *request) reply {
			s.over = true
			return reply{"ok": true}
		}),

		// the show
		"next": simple(func(s *Show, _ *request) reply {
			if s.cur != nil && s.following() == nil || s.cur == nil && !s.goesOn() {
				return refused("end")
			}
			r := s.recorder
			if !s.next(true) && (r == nil || s.recorder == r) { // Only the recording had to stop.
				return refused("left-out") // Each was already said.
			}
			return reply{"ok": true}
		}),
		"play": withLine(func(s *Show, l *Line, _ *request) reply { return outcome(s.play(l)) }),
		"stop": simple(func(s *Show, r *request) reply {
			fade := s.set.Fade
			if r.Now {
				fade = 0
			}
			if !s.stop(fade) {
				return refused("quiet")
			}
			return reply{"ok": true}
		}),
		"automatic": simple(func(s *Show, r *request) reply {
			s.automatic, s.newAir, s.keep = r.On, true, true
			return reply{"ok": true}
		}),
		"microphone": simple(func(s *Show, r *request) reply {
			err := s.setMic(r.On)
			if err == nil {
				s.micTones(r.On)
			}
			return outcome(err)
		}),
		"talk": simple(func(s *Show, _ *request) reply {
			talking, err := s.talk()
			if err != nil {
				return outcome(err)
			}
			s.micTones(talking)
			return reply{"ok": true, "talking": talking}
		}),

		// the stations
		"broadcast": simple(func(s *Show, r *request) reply {
			if !r.On {
				s.leaveAir()
				return reply{"ok": true}
			}
			return outcome(s.goOnAir())
		}),
		"record": simple(func(s *Show, r *request) reply {
			if r.On {
				return outcome(s.record(false))
			}
			return outcome(s.recordStop())
		}),
		"station":        simple(func(s *Show, r *request) reply { return s.changeStation(r) }), // a new one with station 0
		"station-use":    withStation((*Show).useStation),
		"station-remove": withStation((*Show).removeStation),
		// Only for the window in which the person changes it.
		"station-password": withStation(func(s *Show, st *Station, _ *request) reply {
			return reply{"ok": true, "password": s.passwords[st.key()]}
		}),

		// the schedule
		"entry":        simple(func(s *Show, r *request) reply { return s.changeEntry(r) }), // a new one with entry 0
		"entry-use":    withEntry((*Show).useEntry),
		"entry-remove": withEntry((*Show).removeEntry),
		"schedule-use": simple(func(s *Show, r *request) reply { return s.useSchedule(r.On) }), // all of it

		"schedule-start": simple(func(s *Show, _ *request) reply { return s.startSchedule() }),

		// the running order
		"add": func(s *Show, c *client, r *request, answer func(reply)) reply {
			s.add(r.Paths, r.After, s.reading(c), answer)
			return nil
		},
		"open": func(s *Show, c *client, r *request, answer func(reply)) reply {
			s.open(r.Path, r.After, r.Replace, s.reading(c), answer)
			return nil
		},
		// how many songs are in some files and folders, before they are saved
		"scan": func(s *Show, c *client, r *request, answer func(reply)) reply {
			s.scan(c, r.Paths, answer)
			return nil
		},
		"scan-stop": func(_ *Show, c *client, _ *request, _ func(reply)) reply {
			c.scans.Add(1)
			return reply{"ok": true}
		},
		// a place where a recording starts: a new one, or other values for one
		"record-here": simple((*Show).recordHere),
		"save": simple(func(s *Show, r *request) reply {
			tracks := make([]*Track, len(s.lines))
			for i, l := range s.lines {
				tracks[i] = &l.Track
			}
			return outcome(WritePlaylist(r.Path, tracks))
		}),
		"move": withLine(func(s *Show, l *Line, r *request) reply { return outcome(s.move(l, s.index(l)+int(r.By))) }),
		"play-next": withLine(func(s *Show, l *Line, _ *request) reply {
			to := s.pos
			if s.index(l) < s.pos {
				to-- // It is taken out above, and everything moves up.
			}
			return outcome(s.move(l, to))
		}),
		"remove": withLines(func(s *Show, lines []*Line, _ *request) reply { return outcome(s.remove(lines)) }),
		"place": withLines(func(s *Show, lines []*Line, r *request) reply {
			return outcome(s.place(lines, s.find(r.After)))
		}),
		"clear": simple(func(s *Show, _ *request) reply {
			s.remember("clear")
			s.clearRest()
			return reply{"ok": true}
		}),
		"undo": simple(func(s *Show, _ *request) reply {
			what, ok := s.takeBack()
			if !ok {
				return refused("nothing")
			}
			return reply{"ok": true, "what": what}
		}),

		// jingles
		"jingle": withKey(func(s *Show, r *request) reply {
			started, err := s.press(r.Key)
			a := outcome(err)
			a["started"] = started
			return a
		}),
		"set-jingle": withKey(func(s *Show, r *request) reply {
			if r.Path == "" {
				delete(s.jingles, r.Key)
				delete(s.set.Jingles, strconv.Itoa(r.Key))
			} else {
				s.loadJingle(r.Key, r.Path)
				s.set.Jingles[strconv.Itoa(r.Key)] = r.Path
			}
			s.newJingles, s.newSet = true, true
			s.saveSettings()
			return reply{"ok": true}
		}),

		// listening ahead
		"listen": simple(func(s *Show, r *request) reply {
			what := Listening{Line: r.Line, Key: r.Key}
			if j := s.jingles[r.Key]; r.Key != 0 && j != nil {
				what.Track = j.Track
			} else if l := s.find(r.Line); l != nil {
				what.Track = l.Track
			} else {
				return refused("gone")
			}
			from := r.From
			if from < 0 { // from the end
				from = max(what.Length+from, 0)
			}
			return outcome(s.listen(what, from))
		}),
		"listen-by": simple(func(s *Show, r *request) reply {
			if s.listening == nil {
				return refused("nothing")
			}
			at := max(s.listening.voice.Position()+r.By, 0)
			if err := s.listen(*s.listening, at); err != nil {
				return outcome(err)
			}
			return reply{"ok": true, "position": s.listening.voice.Position()}
		}),
		"listen-stop": simple(func(s *Show, _ *request) reply {
			if !s.listenStop() {
				return refused("nothing")
			}
			return reply{"ok": true}
		}),

		// settings
		"set": simple(func(s *Show, r *request) reply { return s.change(r.Settings) }),
		"devices": func(s *Show, _ *client, _ *request, answer func(reply)) reply {
			s.later(func() func() {
				outputs, err := devices("sinks")
				microphones, err2 := devices("sources")
				return func() {
					if err = errors.Join(err, err2); err != nil {
						answer(refused(reason(err)))
						return
					}
					answer(reply{"ok": true, "outputs": outputs, "microphones": microphones})
				}
			})
			return nil
		},
	}
}

// micTones are heard by the person only: up is open, down is closed.
func (s *Show) micTones(open bool) {
	tones := []float64{1760, 1320}
	if open {
		tones = []float64{1320, 1760}
	}
	s.mix.Add(NewTones(70, tones...))
}

// reading gives what tells a window now and then how far something is that it
// asked for. It is called beside the loop.
func (s *Show) reading(c *client) func(reply) {
	say := newPace(s.sayEvery)
	return func(far reply) {
		if say.due() {
			far["event"] = "reading"
			s.post <- func() { c.send(far) }
		}
	}
}

// scan counts the songs in files, folders and playlists.
func (s *Show) scan(c *client, paths []string, answer func(reply)) {
	lib, far, mine := s.library(), s.reading(c), c.scans.Load()
	s.later(func() func() {
		found := 0
		lib.step = func(sound bool) bool {
			if sound {
				found++
			}
			far(reply{"songs": found})
			return c.scans.Load() == mine
		}
		songs := 0
		for _, p := range paths {
			if c.scans.Load() != mine {
				break
			}
			if _, err := os.Stat(p); err == nil {
				songs += len(lib.inside(p))
				found = songs
			}
		}
		return func() { answer(reply{"ok": true, "songs": songs}) }
	})
}

// add puts files, folders and playlists into the running order, after a line.
func (s *Show) add(paths []string, after int64, far func(reply), answer func(reply)) {
	lib := s.library()
	s.later(func() func() {
		found := 0
		step := func(sound bool) bool {
			if sound {
				found++
			}
			far(reply{"songs": found})
			return true
		}
		var tracks []*Track
		var bad []string
		for _, p := range expandTold(paths, step) {
			if isPlaylist(p) {
				if in, err := lib.playlist(p); err == nil {
					// A recording that was chosen together with its cue sheet
					// comes once.
					if strings.EqualFold(filepath.Ext(p), ".cue") && slices.Contains(paths, in[0].Path) {
						continue
					}
					tracks = append(tracks, in...)
					continue
				}
			}
			tracks = append(tracks, &Track{Path: p, Title: fileTitle(p)})
		}
		files := make([]string, len(tracks))
		for i, t := range tracks {
			files[i] = t.Path
		}
		var lines []*Line
		for i, t := range probeAll(files, func(n int) { far(reply{"count": n, "of": len(files)}) }) {
			if t == nil {
				bad = append(bad, filepath.Base(files[i]))
				continue
			}
			lines = append(lines, &Line{Track: *t})
		}
		return func() { s.added("add", lines, bad, after, answer) }
	})
}

// open reads a running order that was saved. Songs that can't be found stay in
// it, so that the person sees what is missing.
func (s *Show) open(path string, after int64, replace bool, far func(reply), answer func(reply)) {
	lib := s.library()
	s.later(func() func() {
		tracks, err := lib.playlist(path)
		if err != nil {
			return func() { answer(refused(reason(err))) }
		}
		files := make([]string, len(tracks))
		for i, t := range tracks {
			files[i] = t.Path
		}
		var bad []string
		lines := make([]*Line, len(tracks))
		for i, t := range probeAll(files, func(n int) { far(reply{"count": n, "of": len(files)}) }) {
			if t == nil {
				lines[i] = &Line{Track: *tracks[i], Missing: true}
				bad = append(bad, tracks[i].Title)
			} else {
				lines[i] = &Line{Track: *t}
			}
		}
		return func() {
			if replace && len(lines) > 0 {
				s.remember("open")
				s.clearRest()
				s.added("", lines, bad, 0, answer)
				return
			}
			s.added("open", lines, bad, after, answer)
		}
	})
}

func (s *Show) added(what string, lines []*Line, bad []string, after int64, answer func(reply)) {
	if len(lines) == 0 {
		answer(reply{"ok": false, "why": "nothing-found", "bad": bad})
		return
	}
	if what != "" {
		s.remember(what)
	}
	s.insert(s.find(after), lines)
	secs := 0.0
	for _, l := range lines {
		secs += l.Length
	}
	answer(reply{"ok": true, "added": len(lines), "first": lines[0].ID, "last": lines[len(lines)-1].ID,
		"seconds": secs, "bad": bad, "next": s.upNext() == lines[0]})
}

// change takes new values for some of the settings.
func (s *Show) change(some json.RawMessage) reply {
	was := s.set
	set := s.set
	set.Jingles, set.Stations = nil, nil // They have requests of their own.
	if err := json.Unmarshal(some, &set); err != nil {
		return reply{"ok": false, "why": "not-understood", "detail": err.Error()}
	}
	set.Jingles, set.Stations, set.ScheduleOff = was.Jingles, was.Stations, was.ScheduleOff
	set.tidy()
	s.set, s.newSet = set, true
	s.saveSettings()
	s.mix.SetLevels(float32(set.UnderVoice/100), set.HearMic)
	s.mix.Mute(set.Muted)
	for _, o := range []struct{ name, was, is string }{{"monitor", was.HearOn, set.HearOn},
		{"cue", was.ListenOn, set.ListenOn}, {"program", was.AlsoTo, set.AlsoTo}} {
		if o.was != o.is {
			s.openOutput(o.name)
		}
	}
	if s.micOn && was.Microphone != set.Microphone {
		s.mix.DropMic()
		if err := s.setMic(true); err != nil {
			s.closeMic("mic-lost")
		}
	}
	return reply{"ok": true}
}

// device is a sound card or a microphone, as PipeWire knows it and as a person
// calls it.
type device struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

func devices(kind string) ([]device, error) {
	out, err := exec.Command("pactl", "-f", "json", "list", kind).Output()
	if err != nil {
		return nil, err
	}
	var found []struct {
		Name        string
		Description string
	}
	if err := json.Unmarshal(out, &found); err != nil {
		return nil, err
	}
	all := []device{}
	for _, d := range found {
		label := d.Description
		if label == "" || label == "(null)" {
			label = d.Name
		}
		all = append(all, device{d.Name, label})
	}
	// What an output plays can be recorded too. Those come last, as they are
	// rarely what somebody looks for as a microphone.
	slices.SortStableFunc(all, func(a, b device) int {
		last := func(d device) int {
			if strings.HasSuffix(d.Name, ".monitor") {
				return 1
			}
			return 0
		}
		return last(a) - last(b)
	})
	return all, nil
}

// ----- telling the windows -----

func (s *Show) orderNow() reply {
	lines := s.lines
	if lines == nil {
		lines = []*Line{}
	}
	undo := ""
	if len(s.undo) > 0 {
		undo = s.undo[len(s.undo)-1].what
	}
	return reply{"lines": lines, "position": s.pos, "undo": undo}
}

func (s *Show) airNow() reply {
	tenth := func(x float64) float64 { return math.Round(x*10) / 10 }
	a := reply{"automatic": s.automatic, "microphone": s.micOn}
	if s.recorder != nil {
		a["recording"] = reply{"file": s.recorder.path, "since": s.recorder.began}
	}
	if s.cur != nil {
		a["line"] = s.cur.line.ID
		a["position"] = tenth(s.cur.voice.Position())
		if m := s.cur.parts.mark(); m != nil {
			a["part"] = m
		}
		if left, known := s.left(); known {
			a["left"] = tenth(left)
		}
	}
	keys := []int{}
	for k := range s.ringing {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	a["jingles"] = keys
	if s.listening != nil {
		listening := reply{"line": s.listening.Line, "key": s.listening.Key,
			"position": tenth(s.listening.voice.Position()), "length": s.listening.Length}
		if m := s.listening.parts.mark(); m != nil {
			listening["part"] = m
		}
		a["listening"] = listening
	}
	return a
}

func (s *Show) jinglesNow() []*Jingle {
	all := []*Jingle{}
	for key := 1; key <= JingleKeys; key++ {
		if j := s.jingles[key]; j != nil {
			all = append(all, j)
		}
	}
	return all
}

const clockEvery = 500 * time.Millisecond

// flush tells the windows what has changed.
func (s *Show) flush() {
	now := s.now()
	moving := (s.cur != nil || s.listening != nil) && now.Sub(s.airSent) >= clockEvery
	if len(s.windows) > 0 {
		for _, e := range []struct {
			event string
			is    bool
			what  func() any
		}{
			{"order", s.newOrder, func() any { return s.orderNow() }},
			{"jingles", s.newJingles, func() any { return s.jinglesNow() }},
			{"settings", s.newSet, func() any { return s.set }},
			{"stream", s.newStream, func() any { return s.streamNow() }},
			{"schedule", s.newSchedule, func() any { return s.scheduleNow() }},
			{"air", s.newAir || moving, func() any { return s.airNow() }},
		} {
			if !e.is {
				continue
			}
			m := reply{"event": e.event, e.event: e.what()}
			for c := range s.windows {
				c.send(m)
			}
		}
	}
	if s.newAir || moving {
		s.airSent = now
	}
	s.newOrder, s.newJingles, s.newSet, s.newAir, s.newStream = false, false, false, false, false
	s.newSchedule = false
}
