package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Cue sheets. Each recording has one beside it, which says what played when.
// Other players read it too. Here the titles are said while a recording plays.
//
// A recording and its cue sheet carry the same number, so they are brought
// together again when one of them was moved or got another name.

// Mark is where something begins in a recording.
type Mark struct {
	At     float64 `json:"at"` // seconds
	Title  string  `json:"title"`
	Artist string  `json:"artist,omitempty"`
}

// CueSheet is what a cue sheet says.
type CueSheet struct {
	ID    string // of the recording; "" when another program made it
	File  string // the sound file, as it is written there
	Marks []Mark
}

const (
	cueNumber = "SONA-RECORDING" // in the cue sheet, after REM
	tagNumber = "SONA_RECORDING" // in the sound file
	cueFrames = 75               // a cue sheet counts in parts of a second
	lookedAt  = 50000            // files, before the search for a moved one is given up
)

func newNumber() string {
	b := make([]byte, 12)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func cueOf(path string) string { return strings.TrimSuffix(path, filepath.Ext(path)) + ".cue" }

// text is the cue sheet as it is written into its file.
func (c *CueSheet) text() []byte {
	word := strings.NewReplacer(`"`, "'", "\r", " ", "\n", " ")
	kind := "WAVE" // also for FLAC
	if strings.EqualFold(filepath.Ext(c.File), ".mp3") {
		kind = "MP3"
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "REM %s %s\nTITLE \"%s\"\nFILE \"%s\" %s\n", cueNumber, c.ID, word.Replace(fileTitle(c.File)),
		word.Replace(c.File), kind)
	for i, m := range c.Marks {
		fmt.Fprintf(&b, "  TRACK %02d AUDIO\n    TITLE \"%s\"\n", i+1, word.Replace(m.Title))
		if m.Artist != "" {
			fmt.Fprintf(&b, "    PERFORMER \"%s\"\n", word.Replace(m.Artist))
		}
		at := int(math.Round(m.At * cueFrames))
		fmt.Fprintf(&b, "    INDEX 01 %02d:%02d:%02d\n", at/cueFrames/60, at/cueFrames%60, at%cueFrames)
	}
	return b.Bytes()
}

var (
	cueFile  = regexp.MustCompile(`(?i)^FILE\s+(?:"([^"]*)"|(\S+))`)
	cueIndex = regexp.MustCompile(`(?i)^INDEX\s+0?1\s+(\d+):(\d+):(\d+)`)
	errNoCue = errors.New("no-cue")
)

// readCue reads a cue sheet, also one of another program.
func readCue(path string) (*CueSheet, error) {
	if st, err := os.Stat(path); err != nil {
		return nil, err
	} else if !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return nil, errNoCue
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	all := string(b)
	if !utf8.Valid(b) { // from an old Windows program
		r := make([]rune, len(b))
		for i, x := range b {
			r[i] = rune(x)
		}
		all = string(r)
	}
	c, track := &CueSheet{}, Mark{}
	for _, line := range strings.Split(all, "\n") {
		line = strings.TrimSpace(line)
		word, rest, _ := strings.Cut(line, " ")
		rest = strings.Trim(strings.TrimSpace(rest), `"`)
		switch strings.ToUpper(word) {
		case "REM":
			if id, ok := strings.CutPrefix(rest, cueNumber+" "); ok {
				c.ID = strings.TrimSpace(id)
			}
		case "FILE":
			if c.File != "" {
				return c, nil // One file for each song: then nothing has to be looked up in it.
			}
			if m := cueFile.FindStringSubmatch(line); m != nil {
				c.File = m[1] + m[2]
			}
		case "TRACK":
			track = Mark{Title: "Track " + strings.Fields(rest + " ?")[0]}
		case "TITLE":
			track.Title = rest
		case "PERFORMER":
			track.Artist = rest
		case "INDEX":
			if m := cueIndex.FindStringSubmatch(line); m != nil {
				n := func(i int) float64 { x, _ := strconv.Atoi(m[i]); return float64(x) }
				track.At = n(1)*60 + n(2) + n(3)/cueFrames
				c.Marks = append(c.Marks, track)
			}
		}
	}
	if c.File == "" {
		return nil, errNoCue
	}
	return c, nil
}

// baseOf is the name of a file that may be written as Windows does.
func baseOf(name string) string {
	return name[strings.LastIndexAny(name, `/\`)+1:]
}

// search looks through a folder and all in it for a file that fits.
func search(root string, fits func(path string) bool) (found string) {
	n := 0
	root += string(filepath.Separator) // also into a link to a folder
	filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
		if n++; n > lookedAt {
			return filepath.SkipAll
		}
		if err != nil {
			return nil
		}
		if e.IsDir() {
			if p != root && strings.HasPrefix(e.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if fits(p) {
			found = p
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// Library knows where the recordings and their cue sheets were.
type Library struct {
	index   string   // the file that keeps it
	folders []string // where recordings go
	quiet   time.Duration
	step    func(sound bool) bool // for expandTold, or nil
}

func (s *Show) library() Library {
	l := Library{quiet: s.quiet, index: filepath.Join(filepath.Dir(s.keptFile), "recordings.json")}
	if s.set.RecordFolder != "" {
		l.folders = append(l.folders, s.set.RecordFolder)
	}
	l.folders = append(l.folders, usualRecordFolder())
	return l
}

// read gives the cue sheets by the numbers of their recordings.
func (l Library) read() map[string]string {
	var known map[string]string
	if b, err := os.ReadFile(l.index); err == nil {
		json.Unmarshal(b, &known)
	}
	if known == nil {
		known = map[string]string{}
	}
	return known
}

// cueFor finds the cue sheet of a sound file: beside it, where it was written,
// in the folders for recordings, and at last anywhere in the music folder. nil
// when there is none.
func (l Library) cueFor(t *Track) *CueSheet {
	ours := func(path string) *CueSheet {
		c, err := readCue(path)
		if err != nil || len(c.Marks) == 0 || t.Recording != "" && c.ID != t.Recording {
			return nil
		}
		return c
	}
	if c := ours(cueOf(t.Path)); c != nil && (t.Recording != "" || c.ID == "") {
		return c
	}
	isCue := func(p string) bool { return strings.EqualFold(filepath.Ext(p), ".cue") }
	beside, _ := os.ReadDir(filepath.Dir(t.Path))
	for _, e := range beside {
		if p := filepath.Join(filepath.Dir(t.Path), e.Name()); isCue(p) {
			if c := ours(p); c != nil && (t.Recording != "" || c.ID == "" && baseOf(c.File) == filepath.Base(t.Path)) {
				return c
			}
		}
	}
	if t.Recording == "" {
		return nil // Not one of ours: then it is nowhere else.
	}
	if p := l.read()[t.Recording]; p != "" {
		if c := ours(p); c != nil {
			return c
		}
	}
	for _, root := range append(slices.Clone(l.folders), musicFolder()) {
		if p := search(root, func(p string) bool { return isCue(p) && ours(p) != nil }); p != "" {
			return ours(p)
		}
	}
	return nil
}

// soundOf finds the sound file of a cue sheet in the same way. The name that is
// written there is given when it is nowhere.
func (l Library) soundOf(path string, c *CueSheet) string {
	name := baseOf(c.File)
	beside := filepath.Join(filepath.Dir(path), name)
	is := func(p string) bool {
		if c.ID == "" {
			return filepath.Base(p) == name
		}
		t, err := Probe(p)
		return err == nil && t.Recording == c.ID
	}
	some := []string{beside}
	if filepath.IsAbs(c.File) {
		some = append(some, c.File)
	}
	roots := append([]string{filepath.Dir(path)}, l.folders...)
	if was := l.read()[c.ID]; was != "" {
		some = append(some, filepath.Join(filepath.Dir(was), name))
		roots = append(roots, filepath.Dir(was))
	}
	for _, p := range some {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && is(p) {
			return p
		}
	}
	roots = append(roots, musicFolder())
	// By its name first: that is quick. Then by its number, in what can be one.
	for _, root := range roots {
		if p := search(root, func(p string) bool { return filepath.Base(p) == name && is(p) }); p != "" {
			return p
		}
	}
	if c.ID != "" {
		ending := filepath.Ext(name)
		tried := 0
		for _, root := range roots {
			if p := search(root, func(p string) bool {
				if filepath.Ext(p) != ending || tried >= 2000 {
					return false
				}
				tried++
				return is(p)
			}); p != "" {
				return p
			}
		}
	}
	return beside
}

// playlist reads a playlist or a cue sheet. A cue sheet is its one recording.
func (l Library) playlist(path string) ([]*Track, error) {
	if !strings.EqualFold(filepath.Ext(path), ".cue") {
		return ReadPlaylist(path)
	}
	c, err := readCue(path)
	if err != nil {
		return nil, err
	}
	p := l.soundOf(path, c)
	return []*Track{{Path: p, Title: fileTitle(p), Recording: c.ID}}, nil
}

// ----- while it is recorded -----

// mark writes into the cue sheet what begins now. frame is when, as the mixer
// counts.
func (s *Show) mark(title, artist string, frame int64) {
	r := s.recorder
	if r == nil {
		return
	}
	at := max(float64(frame-r.sink.from-r.sink.lost.Load()*BlockFrames)/Rate, 0)
	m := Mark{At: at, Title: title, Artist: artist}
	if n := len(r.cue.Marks); n > 0 {
		last := &r.cue.Marks[n-1]
		if last.Title == title && last.Artist == artist && title == talkTitle {
			return
		}
		if r.opens && n == 1 && at < 1 { // The moment until the first song has no title.
			m.At = last.At
			*last = m
			r.opens = false
			s.writeCue(r)
			return
		}
		if at-last.At < 1.0/cueFrames { // Nothing was heard of the last one.
			*last = m
			s.writeCue(r)
			return
		}
	}
	r.cue.Marks = append(r.cue.Marks, m)
	s.writeCue(r)
}

const talkTitle = "Talk break"

// writeCue is called after each mark, so that the cue sheet is there after a
// crash too.
func (s *Show) writeCue(r *Recorder) {
	if err := writeWhole(cueOf(r.path), r.cue.text(), 0o644); err != nil && !r.cueFailed {
		r.cueFailed = true
		s.tell(Note{What: "cue-failed", File: r.path, Urgent: true})
	}
}

// beginCue makes the cue sheet of a recording that has just begun.
func (s *Show) beginCue(r *Recorder) {
	l := s.library()
	known := l.read()
	known[r.cue.ID] = cueOf(r.path)
	if err := writeJSON(l.index, known); err != nil {
		fmt.Fprintln(os.Stderr, "the place of the cue sheet was not kept:", err)
	}
	if s.cur != nil {
		t := &s.cur.line.Track
		s.mark(t.Title, t.Artist, r.sink.from)
	} else {
		s.mark(fileTitle(r.path), "", r.sink.from)
	}
}

// ----- while a recording plays -----

// Parts are the songs in a sound file that has a cue sheet, and the one that
// was heard last.
type Parts struct {
	marks []Mark
	now   int // its place in marks, from 1; 0 is none yet
}

func (p *Parts) at(secs float64) *Mark {
	p.now = 0
	for i := range p.marks {
		if p.marks[i].At <= secs+0.02 {
			p.now = i + 1
		}
	}
	return p.mark()
}

func (p *Parts) mark() *Mark {
	if p.now == 0 {
		return nil
	}
	return &p.marks[p.now-1]
}

// findParts looks for the cue sheet of what begins to play. take gets it on the
// loop.
func (s *Show) findParts(t Track, take func(marks []Mark)) {
	l := s.library()
	s.later(func() func() {
		c := l.cueFor(&t)
		return func() {
			if c != nil {
				marks := c.Marks
				if len(marks) > 0 && marks[0].Title == t.Title && marks[0].Artist == "" {
					marks = marks[1:] // What comes before the first song has the name of the recording.
				}
				take(marks)
			} else if t.Recording != "" {
				s.tell(Note{What: "no-cue", Track: &t})
			}
		}
	})
}

// watchParts says each song of a recording as it begins.
func (s *Show) watchParts() {
	look := func(p *Parts, v *Voice) bool {
		was := p.now
		m := p.at(v.Position())
		if m == nil || p.now == was {
			return false
		}
		s.newAir = true
		s.tell(Note{What: "part", Track: &Track{Title: m.Title, Artist: m.Artist}})
		return true
	}
	if s.cur != nil && look(&s.cur.parts, s.cur.voice) {
		s.titleNow()
	}
	if s.listening != nil {
		look(&s.listening.parts, s.listening.voice)
	}
}
