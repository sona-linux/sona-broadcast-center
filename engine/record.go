package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Recording: ffmpeg writes what the listeners hear into a file. It takes the
// program, as a station does, so neither the screen reader nor what the person
// listens to ahead is ever in it.

// recordAs is how a recording is written. All of them can still be played when
// the computer loses its power in the middle of a show, which a WAV file can't
// promise.
type recordAs struct {
	args   []string
	ending string
}

var recordings = map[string]recordAs{
	"mp3-128": {[]string{"-ar", "44100", "-c:a", "libmp3lame", "-b:a", "128k"}, ".mp3"},
	"mp3-192": {[]string{"-ar", "44100", "-c:a", "libmp3lame", "-b:a", "192k"}, ".mp3"},
	"mp3-320": {[]string{"-ar", "44100", "-c:a", "libmp3lame", "-b:a", "320k"}, ".mp3"},
	"flac":    {[]string{"-c:a", "flac"}, ".flac"},
}

const (
	recordHolds  = 30               // seconds of sound that wait for a slow disk
	recordEnding = 15 * time.Second // what writing the end may take
)

var (
	errRecording = errors.New("recording")     // one runs already
	errNotOne    = errors.New("not-recording") // none runs
	errFull      = errors.New("disk-full")
	errRecorder  = errors.New("recorder")
	errNoFolder  = errors.New("record-folder") // nothing can be written there
)

// Recorder writes the show into a file until it is stopped.
type Recorder struct {
	path   string
	cmd    *exec.Cmd
	sink   *sink
	began  time.Time
	byAir  bool // it began by itself when the show went on the air
	opens  bool // it began at a place in the running order, and what plays next has not begun
	stop   chan struct{}
	done   chan struct{} // closed when the file is whole, or has failed
	err    error         // why it failed; to be read after done
	blocks int64         // what was written; to be read after done
	gaps   bool          // it was said that sound is missing

	cue       CueSheet
	cueFailed bool
}

// musicFolder is the person's own music folder, whatever it is called in their
// language.
func musicFolder() string {
	home, _ := os.UserHomeDir()
	if f, err := os.Open(filepath.Join(folder("XDG_CONFIG_HOME", ".config"), "user-dirs.dirs")); err == nil {
		defer f.Close()
		for in := bufio.NewScanner(f); in.Scan(); {
			where, ok := strings.CutPrefix(strings.TrimSpace(in.Text()), "XDG_MUSIC_DIR=")
			if !ok {
				continue
			}
			where = strings.Trim(where, `"`)
			if rest, ok := strings.CutPrefix(where, "$HOME"); ok {
				where = home + rest
			}
			if filepath.IsAbs(where) {
				return where
			}
		}
	}
	return filepath.Join(home, "Music")
}

// usualRecordFolder is where recordings go when the person chose no folder.
func usualRecordFolder() string { return filepath.Join(musicFolder(), "Sona Broadcasts") }

// newFile makes an empty file with a name that nothing had before.
func newFile(dir, name, ending string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for n := 1; ; n++ {
		path := filepath.Join(dir, name+ending)
		if n > 1 {
			path = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", name, n, ending))
		}
		if _, err := os.Lstat(cueOf(path)); err == nil {
			continue // Another recording has its cue sheet there.
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		err = f.Chmod(0o644) // As any other music file of theirs.
		f.Close()
		return path, err
	}
}

func startRecorder(mix *Mixer, dir, name, kind string, now time.Time) (*Recorder, error) {
	as := recordings[kind]
	path, err := newFile(dir, name, as.ending)
	if errors.Is(err, syscall.ENOSPC) {
		return nil, errFull
	} else if err != nil {
		fmt.Fprintln(os.Stderr, "no recording:", err)
		return nil, errNoFolder
	}
	args := append([]string{"-nostdin", "-v", "error", "-y", "-f", "f32le", "-ar", strconv.Itoa(Rate),
		"-ac", strconv.Itoa(Channels), "-i", "pipe:0"}, as.args...)
	id := newNumber()
	args = append(args, "-metadata", tagNumber+"="+id)
	cmd := exec.Command("ffmpeg", append(args, "-flush_packets", "1", "file:"+path)...)
	// Not withParent: when we end by force, its input ends, and it still
	// writes the end of the file.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		os.Remove(path) // Ours, and empty.
		return nil, errRecorder
	}
	r := &Recorder{path: path, cmd: cmd, sink: mix.addSink(recordHolds), began: now,
		stop: make(chan struct{}), done: make(chan struct{}), cue: CueSheet{ID: id, File: filepath.Base(path)}}
	go func() {
		<-r.stop
		select {
		case <-r.done:
		case <-time.After(recordEnding):
			cmd.Process.Kill()
		}
	}()
	go func() {
		defer close(r.done)
		r.err = r.write(in)
		mix.dropSink(r.sink)
		in.Close() // Then ffmpeg writes the end of the file.
		if r.err != nil {
			cmd.Process.Kill()
		}
		if err := cmd.Wait(); err != nil && r.err == nil {
			r.err = errRecorder
		}
		if r.err != nil && full(dir) {
			r.err = errFull
		}
	}()
	return r, nil
}

// write gives ffmpeg the sound, and after the stop what was still waiting.
func (r *Recorder) write(in interface{ Write([]byte) (int, error) }) error {
	put := func(b []byte) error {
		if _, err := in.Write(b); err != nil {
			return errRecorder
		}
		r.blocks++
		return nil
	}
	for {
		select {
		case b := <-r.sink.blocks:
			if err := put(b); err != nil {
				return err
			}
		case <-r.stop:
			for {
				select {
				case b := <-r.sink.blocks:
					if err := put(b); err != nil {
						return err
					}
				default:
					return nil
				}
			}
		}
	}
}

func full(dir string) bool {
	var st syscall.Statfs_t
	return syscall.Statfs(dir, &st) == nil && st.Bavail*uint64(st.Bsize) < 1<<20
}

// ----- the show's side of it -----

// record begins a recording.
func (s *Show) record(byAir bool) error {
	if s.recorder != nil {
		return errRecording
	}
	r, err := s.newRecorder("", "")
	if err != nil {
		return err
	}
	r.byAir = byAir
	s.recorder, s.newAir = r, true
	s.tell(Note{What: "recording", File: r.path})
	s.beginCue(r)
	return nil
}

// newRecorder writes into a folder, under a name. Each can be "": then it is the
// folder of the settings, and the day and the time.
func (s *Show) newRecorder(dir, name string) (*Recorder, error) {
	if dir == "" {
		dir = s.set.RecordFolder
	}
	if dir == "" {
		dir = usualRecordFolder()
	}
	now := s.now()
	if name == "" {
		name = now.Format("Show 2006-01-02 15-04")
	}
	return startRecorder(s.mix, dir, name, s.set.RecordAs, now)
}

// recordStop ends the recording. That it is whole is said when it is.
func (s *Show) recordStop() error {
	r := s.recorder
	if r == nil {
		return errNotOne
	}
	s.recorder, s.newAir = nil, true
	s.mix.dropSink(r.sink)
	close(r.stop)
	s.finishing.Add(1)
	s.later(func() func() {
		<-r.done
		s.finishing.Done()
		return func() { s.recorded(r) }
	})
	return nil
}

func (s *Show) recorded(r *Recorder) {
	n := Note{What: "recorded", File: r.path, Seconds: float64(r.blocks) * BlockFrames / Rate}
	if !r.cueFailed {
		n.Count = len(r.cue.Marks)
	}
	if r.err != nil {
		n.What, n.Why, n.Urgent = "record-failed", reason(r.err), true
	}
	s.tell(n)
}

// watchRecorder notices a recording that has failed, or that misses sound, and
// one that began with the broadcast when that is over.
func (s *Show) watchRecorder() {
	r := s.recorder
	if r == nil {
		return
	}
	select {
	case <-r.done:
		s.recorder, s.newAir = nil, true
		close(r.stop)
		s.recorded(r)
		return
	default:
	}
	if r.sink.lost.Load() > 0 && !r.gaps {
		r.gaps = true
		s.tell(Note{What: "record-gaps", File: r.path, Urgent: true})
	}
	if r.byAir && len(s.streams) == 0 {
		s.recordStop()
	}
}
