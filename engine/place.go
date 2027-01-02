package main

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A place in the running order where a recording starts, before anything else
// plays. It has a name for the recording and a folder. Its path is a line that
// other programs take for a remark, with both of them in it. So it goes
// wherever a path goes: into playlists, when it is copied, and through the
// schedule. There are places too where the recording that runs stops.

// RecordHere is the recording that starts at a place. Each can be "": then it
// is the day and the time, and the folder of the settings.
type RecordHere struct {
	Name   string `json:"name"`
	Folder string `json:"folder"`
	Stop   bool   `json:"stop,omitempty"` // none starts here: the one that runs stops
}

const (
	placeMark = "#SONA-START-RECORDING "
	stopMark  = "#SONA-STOP-RECORDING"
	nameMost  = 200 // bytes; a name of a file can have 255, with its number and its ending
)

func isPlace(path string) bool { return path == stopMark || strings.HasPrefix(path, placeMark) }

// readPlace reads the line of a playlist. It gives nil when it is another one.
func readPlace(line string) *Track {
	if line == stopMark {
		return newPlace(RecordHere{Stop: true})
	}
	rest, ok := strings.CutPrefix(line, placeMark)
	var h RecordHere
	if !ok || json.Unmarshal([]byte(rest), &h) != nil {
		return nil
	}
	return newPlace(h)
}

func newPlace(h RecordHere) *Track {
	if h.Stop {
		return &Track{Path: stopMark, Title: "Stop recording", Record: &RecordHere{Stop: true}}
	}
	h.Name = tidyName(h.Name)
	if !filepath.IsAbs(h.Folder) {
		h.Folder = ""
	}
	b, _ := json.Marshal(h)
	t := &Track{Path: placeMark + string(b), Title: "Start recording", Record: &h}
	if h.Name != "" {
		t.Title += ": " + h.Name
	}
	return t
}

// tidyName makes what somebody typed fit for the name of a file.
func tidyName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r == '/' {
			return '-'
		} else if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(name, ""))
	name = strings.TrimSpace(name)
	for _, as := range recordings {
		if n := len(name) - len(as.ending); n > 0 && strings.EqualFold(name[n:], as.ending) {
			name = name[:n] // It gets the ending of its kind.
			break
		}
	}
	if len(name) > nameMost {
		n := nameMost
		for !utf8.RuneStart(name[n]) {
			n--
		}
		name = name[:n]
	}
	return strings.TrimSpace(strings.TrimLeft(name, ". ")) // A dot would hide the file.
}

func songsIn(lines []*Line) (n int) {
	for _, l := range lines {
		if l.isSong() {
			n++
		}
	}
	return n
}

// ----- the show's side of it -----

// recordPassed starts or stops a recording at a place before a line that begins now.
// It counts also when the person starts a song further down. Of several, the
// last one counts.
func (s *Show) recordPassed(l *Line) {
	var here *Line
	for i := s.pos; i < s.index(l); i++ {
		if p := s.lines[i]; p.Record != nil && p.State == "" {
			p.State, p.At = "played", s.now()
			here = p
		}
	}
	if here == nil {
		return
	}
	s.ordered()
	if here.Record.Stop {
		s.recordStop() // When none runs, nothing has to stop.
		return
	}
	// The new one begins before the old one ends. So nothing is lost between
	// them, and the old one goes on when the new one can't be written.
	old := s.recorder
	r, err := s.newRecorder(here.Record.Folder, here.Record.Name)
	if err != nil {
		s.tell(Note{What: "record-not-begun", File: here.Record.Name, Why: reason(err), Still: old != nil, Urgent: true})
		return
	}
	if old != nil {
		r.byAir = old.byAir
		s.recordStop()
	}
	r.opens = true
	s.recorder, s.newAir = r, true
	s.tell(Note{What: "recording", File: r.path, Why: "place"})
	s.beginCue(r)
}

// stopHere stops the recording when a song or a talk break is over and the place
// for it comes next. Nothing has to follow, as it is mostly the last line.
func (s *Show) stopHere() {
	for l := s.upNext(); l != nil && l.Record != nil && l.Record.Stop; l = s.upNext() {
		l.State, l.At = "played", s.now()
		s.pos++
		s.ordered()
		s.recordStop()
	}
}

// lastPlace is the last place of some lines, or nil.
func lastPlace(lines []*Line) *Line {
	for _, l := range slices.Backward(lines) {
		if l.Record != nil {
			return l
		}
	}
	return nil
}

// recordHere makes a place before a line, or at the end, or gives the one in Line
// another name or folder. A place where a recording stops comes after a line.
func (s *Show) recordHere(r *request) reply {
	var h RecordHere
	l := s.find(r.Line)
	if r.Line != 0 && (l == nil || l.Record == nil || l.Record.Stop) {
		return refused("gone")
	}
	if err := json.Unmarshal(r.Settings, &h); err != nil {
		return reply{"ok": false, "why": "not-understood", "detail": err.Error()}
	}
	t := newPlace(h)
	if h.Stop {
		if l != nil {
			return refused("gone")
		}
		l = &Line{Track: *t}
		s.remember("add")
		s.insert(s.find(r.After), []*Line{l})
		return reply{"ok": true, "first": l.ID}
	}
	if l == nil {
		l = &Line{ID: s.newID()}
		at := s.index(s.find(r.Before))
		if at < 0 {
			at = len(s.lines)
		}
		s.remember("add")
		s.lines = slices.Insert(s.lines, max(at, s.pos), l)
	}
	l.Track = *t
	s.ordered()
	return reply{"ok": true, "first": l.ID}
}
