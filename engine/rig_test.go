package main

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The tests have a home folder of their own: nobody's music is looked through.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "sbc-home-")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	os.Unsetenv("XDG_CONFIG_HOME")
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

// rig runs a show with no sound card, much faster than it plays, and keeps all
// three mixes. Its songs are not music: each is one steady level, so every
// frame of a mix says exactly what was heard in it.
type rig struct {
	t                     *testing.T
	s                     *Show
	window                *client
	program, monitor, cue []float32 // the left side
	mic                   *micInput
	voice                 float32 // what the microphone gives
	unplugged             bool    // it gives nothing at all
	blocks                int
	messages              []map[string]any // what the window was told, since it was looked at
}

func newRig(t *testing.T) *rig {
	t.Parallel()
	return rigIn(t)
}

func rigIn(t *testing.T) *rig {
	t.Helper()
	dir := t.TempDir()
	r := &rig{t: t, voice: 0.05}
	mix := NewMixer()
	mix.patient = true
	mix.openMic = func(string) (*micInput, error) {
		r.mic = &micInput{blocks: make(chan []float32, 2*micBacklog)}
		return r.mic, nil
	}
	r.s = NewShow(mix, filepath.Join(dir, "config", "settings.json"), filepath.Join(dir, "state", "show.json"))
	start := time.Date(2026, 12, 26, 20, 0, 0, 0, time.UTC)
	r.s.now = func() time.Time { return start.Add(time.Duration(r.blocks) * BlockTime) }
	r.s.aside = func(work func()) { work() }
	r.s.post = make(chan func(), 100000) // Nobody empties it while that works.
	r.s.aloneSince = start
	r.s.playlistFolder, r.s.sayEvery, r.s.quiet = filepath.Join(dir, "playlists"), 0, 0
	here, _ := net.Pipe()
	r.window = &client{front: true, conn: here, out: make(chan []byte, 100000)}
	r.s.windows[r.window] = true
	t.Cleanup(func() {
		for _, v := range r.s.mix.voices {
			v.Close()
		}
	})
	return r
}

// settle does what waits for the loop.
func (r *rig) settle() {
	for {
		select {
		case f := <-r.s.post:
			f()
			continue
		default:
		}
		break
	}
	r.s.heard()
	r.s.flush()
}

// play lets the show go on for some seconds.
func (r *rig) play(secs float64) {
	r.settle()
	for range int(math.Ceil(secs * Rate / BlockFrames)) {
		if r.mic != nil {
			b := make([]float32, BlockSamples)
			for i := range b {
				b[i] = r.voice
			}
			for !r.unplugged && len(r.mic.blocks) <= micCushion {
				r.mic.blocks <- b
			}
		}
		r.s.mix.render()
		for i := 0; i < BlockSamples; i += Channels {
			r.program = append(r.program, r.s.mix.program[i])
			r.monitor = append(r.monitor, r.s.mix.monitor[i])
			r.cue = append(r.cue, r.s.mix.cue[i])
		}
		r.blocks++
		r.settle()
		if r.blocks%5 == 0 {
			r.s.tick()
			r.settle()
		}
	}
}

func (r *rig) seconds() float64 { return float64(len(r.program)) / Rate }

// ask does what the window asks for, and gives the answer.
func (r *rig) ask(asked request) map[string]any {
	r.t.Helper()
	asked.ID = 4242
	r.said("") // nothing old
	r.s.do(r.window, &asked)
	r.settle()
	r.said("answer")
	for _, m := range r.messages {
		if m["id"] == 4242.0 {
			return m
		}
	}
	r.t.Fatalf("no answer to %q", asked.Do)
	return nil
}

func (r *rig) must(asked request) map[string]any {
	r.t.Helper()
	a := r.ask(asked)
	if a["ok"] != true {
		r.t.Fatalf("%q was refused: %v", asked.Do, a)
	}
	return a
}

// said gives the notes of a kind that the window was told since the last
// time, and forgets them.
func (r *rig) said(what string) []Note {
	var notes []Note
	if what == "" {
		r.messages = nil
	}
	for {
		select {
		case b := <-r.window.out:
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				r.t.Fatal(err)
			}
			if what != "" {
				r.messages = append(r.messages, m)
			}
			continue
		default:
		}
		break
	}
	for _, m := range r.messages {
		if m["event"] == "note" && m["what"] == what {
			b, _ := json.Marshal(m)
			var n Note
			json.Unmarshal(b, &n)
			notes = append(notes, n)
		}
	}
	return notes
}

// song makes a sound file: some seconds at one level, then silence.
func song(t *testing.T, dir, name string, secs, level, silence float64) string {
	t.Helper()
	frames, quiet := int(secs*Rate), int(silence*Rate)
	data := make([]byte, 0, (frames+quiet)*8)
	for i := range (frames + quiet) * Channels {
		x := float32(0)
		if i < frames*Channels {
			x = float32(level)
		}
		data = binary.LittleEndian.AppendUint32(data, math.Float32bits(x))
	}
	h := []byte("RIFF")
	h = binary.LittleEndian.AppendUint32(h, uint32(36+len(data)))
	h = append(h, "WAVEfmt "...)
	h = binary.LittleEndian.AppendUint32(h, 16)
	h = binary.LittleEndian.AppendUint16(h, 3) // numbers with a point
	h = binary.LittleEndian.AppendUint16(h, Channels)
	h = binary.LittleEndian.AppendUint32(h, Rate)
	h = binary.LittleEndian.AppendUint32(h, Rate*8)
	h = binary.LittleEndian.AppendUint16(h, 8)
	h = binary.LittleEndian.AppendUint16(h, 32)
	h = append(h, "data"...)
	h = binary.LittleEndian.AppendUint32(h, uint32(len(data)))
	path := filepath.Join(dir, name+".wav")
	if err := os.WriteFile(path, append(h, data...), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.0005 }

// steady fails unless a mix has one level between two moments, in seconds.
func steady(t *testing.T, name string, mix []float32, from, to, level float64) {
	t.Helper()
	for i := int(from * Rate); i < int(to*Rate); i++ {
		if !near(float64(mix[i]), level) {
			t.Fatalf("%s has %.4f at %.4f seconds, where %.4f belongs (from %.3f to %.3f)",
				name, mix[i], float64(i)/Rate, level, from, to)
		}
	}
}
