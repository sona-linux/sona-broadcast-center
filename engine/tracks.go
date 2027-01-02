package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Track is a sound file and what it says about itself. One without a path is a
// talk break: the show stops there, until the person starts the next song. One
// with Record is a place where a recording starts: see place.go.
type Track struct {
	Path   string  `json:"path"`
	Title  string  `json:"title"`
	Artist string  `json:"artist,omitempty"`
	Length float64 `json:"length,omitempty"` // seconds; 0 when it is not known

	Recording string `json:"recording,omitempty"` // the number of a recording made here: see cue.go

	Record *RecordHere `json:"record,omitempty"`
}

func (t *Track) isBreak() bool { return t.Path == "" }
func (t *Track) isSong() bool  { return t.Path != "" && t.Record == nil }

// breakMark stands for a talk break in a playlist. Other programs take it for a
// remark.
const breakMark = "#SONA-TALK-BREAK"

var soundFiles = map[string]bool{".mp3": true, ".mp2": true, ".flac": true, ".ogg": true, ".oga": true,
	".opus": true, ".wav": true, ".m4a": true, ".m4b": true, ".aac": true, ".wma": true, ".ape": true,
	".wv": true, ".aiff": true, ".aif": true}

func isPlaylist(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".m3u" || ext == ".m3u8" || ext == ".cue"
}

func fileTitle(path string) string {
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}

var errNoSound = errors.New("there is no sound in it")

// Probe reads a file's length, title and artist with ffprobe.
func Probe(path string) (*Track, error) {
	if path == "" {
		return &Track{Title: "Talk break"}, nil
	}
	if t := readPlace(path); t != nil {
		return t, nil
	}
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "a:0",
		"-show_entries", "format=duration:format_tags:stream=duration:stream_tags",
		"-of", "json", "file:"+path).Output()
	if err != nil {
		return nil, errNoSound
	}
	type part struct {
		Duration string
		Tags     map[string]string
	}
	var r struct {
		Format  part
		Streams []part
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, err
	}
	if len(r.Streams) == 0 {
		return nil, errNoSound
	}
	t := &Track{Path: path}
	for _, p := range []part{r.Streams[0], r.Format} {
		if d, _ := strconv.ParseFloat(p.Duration, 64); d > 0 {
			t.Length = d
		}
		for k, v := range p.Tags {
			switch v = strings.TrimSpace(v); strings.ToLower(k) {
			case "title":
				t.Title = v
			case "artist":
				t.Artist = v
			case strings.ToLower(tagNumber):
				t.Recording = v
			}
		}
	}
	if t.Title == "" {
		t.Title = fileTitle(path)
	}
	return t, nil
}

// ProbeAll reads many files, eight at a time. The answer has one place for
// each path, nil where the file could not be read.
func ProbeAll(paths []string) []*Track { return probeAll(paths, func(int) {}) }

// probeAll calls far with how many have been read.
func probeAll(paths []string, far func(n int)) []*Track {
	tracks := make([]*Track, len(paths))
	var wg sync.WaitGroup
	turns := make(chan struct{}, 8)
	for i, p := range paths {
		far(i)
		wg.Add(1)
		turns <- struct{}{}
		go func() {
			defer wg.Done()
			tracks[i], _ = Probe(p)
			<-turns
		}()
	}
	wg.Wait()
	return tracks
}

// expand puts the sound files of a folder in the folder's place, in the order
// of their names.
func expand(paths []string) []string { return expandTold(paths, func(bool) bool { return true }) }

// expandTold calls step for everything it finds, with whether it is a sound
// file. When step gives false, it stops looking.
func expandTold(paths []string, step func(sound bool) bool) []string {
	var all []string
	for _, p := range paths {
		if st, err := os.Stat(p); err != nil || !st.IsDir() {
			all = append(all, p)
			continue
		}
		var inside []string
		// With a slash, a folder that is a link to another one is looked into too.
		filepath.WalkDir(p+string(filepath.Separator), func(f string, e os.DirEntry, err error) error {
			sound := err == nil && !e.IsDir() && soundFiles[strings.ToLower(filepath.Ext(f))]
			if sound {
				inside = append(inside, f)
			}
			if !step(sound) {
				return filepath.SkipAll
			}
			return nil
		})
		sort.Slice(inside, func(i, j int) bool { return byName(inside[i], inside[j]) })
		all = append(all, inside...)
	}
	return all
}

// byName orders names as a person does: "2 Two" before "10 Ten".
func byName(a, b string) bool {
	x, y := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	digit := func(r rune) bool { return r >= '0' && r <= '9' }
	number := func(s []rune) (value string, rest []rune) {
		n := 0
		for n < len(s) && digit(s[n]) {
			n++
		}
		return strings.TrimLeft(string(s[:n]), "0"), s[n:]
	}
	for len(x) > 0 && len(y) > 0 {
		if digit(x[0]) && digit(y[0]) {
			var m, n string
			m, x = number(x)
			n, y = number(y)
			if len(m) != len(n) {
				return len(m) < len(n)
			}
			if m != n {
				return m < n
			}
			continue
		}
		if x[0] != y[0] {
			return x[0] < y[0]
		}
		x, y = x[1:], y[1:]
	}
	if len(x) != len(y) {
		return len(x) < len(y)
	}
	return a < b
}

// ReadPlaylist reads an M3U playlist. What it says of a file is kept, for the
// files that can't be found now. Names without a folder are looked for next to
// the playlist.
func ReadPlaylist(path string) ([]*Track, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var tracks []*Track
	var info string
	for _, line := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "#EXTINF:"); ok {
			info = rest
		}
		if line == breakMark {
			tracks = append(tracks, &Track{Title: "Talk break"})
		} else if t := readPlace(line); t != nil {
			tracks = append(tracks, t)
		}
		if line == "" || line[0] == '#' {
			continue
		}
		if u, err := url.Parse(line); err == nil && u.Scheme == "file" {
			line = u.Path
		}
		if !filepath.IsAbs(line) {
			line = filepath.Join(filepath.Dir(path), line)
		}
		t := &Track{Path: line, Title: fileTitle(line)}
		if length, name, ok := strings.Cut(info, ","); ok {
			if d, _ := strconv.ParseFloat(strings.TrimSpace(length), 64); d > 0 {
				t.Length = d
			}
			if artist, title, ok := strings.Cut(name, " - "); ok {
				t.Artist, t.Title = strings.TrimSpace(artist), strings.TrimSpace(title)
			} else if name = strings.TrimSpace(name); name != "" {
				t.Title = name
			}
		}
		tracks = append(tracks, t)
		info = ""
	}
	return tracks, nil
}

// WritePlaylist writes an M3U playlist that other programs can read too.
func WritePlaylist(path string, tracks []*Track) error {
	return writeWhole(path, playlistText(tracks), 0o644)
}

func playlistText(tracks []*Track) []byte {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for _, t := range tracks {
		if t.isBreak() {
			b.WriteString(breakMark + "\n")
			continue
		}
		if t.Record != nil {
			b.WriteString(t.Path + "\n")
			continue
		}
		name := t.Title
		if t.Artist != "" {
			name = t.Artist + " - " + t.Title
		}
		fmt.Fprintf(&b, "#EXTINF:%d,%s\n%s\n", int(t.Length+0.5), strings.ReplaceAll(name, "\n", " "), t.Path)
	}
	return []byte(b.String())
}
