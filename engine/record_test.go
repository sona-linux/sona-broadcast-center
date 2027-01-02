package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// left gives the left side of a file.
func left(t *testing.T, path string) []float32 {
	t.Helper()
	all, err := readAll(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	one := make([]float32, len(all)/Channels)
	for i := range one {
		one[i] = all[i*Channels]
	}
	return one
}

// A recording has what the listeners hear, frame by frame, from the key that
// began it to the key that ended it, and nothing that only the person hears.
func TestARecording(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.s.set.RecordFolder, r.s.set.RecordAs = filepath.Join(dir, "new", "folder"), "flac"
	r.add(song(t, dir, "one", 4, 0.1, 0), song(t, dir, "two", 60, 0.3, 0))
	if a := r.ask(request{Do: "record"}); a["why"] != "not-recording" {
		t.Fatal(a)
	}
	r.must(request{Do: "next"})
	r.play(2)
	from := len(r.program)
	r.must(request{Do: "record", On: true})
	if n := r.said("recording"); len(n) != 1 || filepath.Base(n[0].File) != "Show 2026-12-26 20-00.flac" {
		t.Fatal(n)
	}
	if a := r.ask(request{Do: "record", On: true}); a["why"] != "recording" {
		t.Fatal(a)
	}
	if r.s.airNow()["recording"] == nil {
		t.Error("the window is not told that it is recorded")
	}
	r.play(1)
	r.must(request{Do: "listen", Line: r.line("two")})
	r.must(request{Do: "microphone", On: true})
	r.play(3)
	to := len(r.program)
	r.must(request{Do: "record"})
	r.play(1)
	done := r.said("recorded")
	if len(done) != 1 || !near(done[0].Seconds, float64(to-from)/Rate) {
		t.Fatal(done)
	}
	got := left(t, done[0].File)
	if len(got) != to-from {
		t.Fatalf("%d frames were recorded, and %d were on the air", len(got), to-from)
	}
	for i, x := range got {
		if !near(float64(x), float64(r.program[from+i])) {
			t.Fatalf("frame %d is %f, and %f was on the air", i, x, r.program[from+i])
		}
	}
	if len(r.s.mix.sinks) != 0 || r.s.airNow()["recording"] != nil {
		t.Error("it is still recorded")
	}
	if st, _ := os.Stat(done[0].File); st.Mode().Perm() != 0o644 {
		t.Error(st.Mode())
	}
}

// Every kind can be read, and no recording is written over.
func TestKindsOfRecordings(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.s.set.RecordFolder = dir
	r.s.now = func() time.Time { return time.Date(2026, 12, 26, 20, 0, 0, 0, time.UTC) }
	for kind := range recordings {
		r.s.set.RecordAs = kind
		r.must(request{Do: "record", On: true})
		r.play(2)
		r.must(request{Do: "record"})
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*[3c]")) // .mp3 and .flac
	sheets, _ := filepath.Glob(filepath.Join(dir, "*.cue"))
	if len(files) != len(recordings) || len(sheets) != len(recordings) {
		t.Fatal(files, sheets)
	}
	for _, f := range files {
		if p, err := Probe(f); err != nil || p.Length < 1.95 || p.Length > 2.1 {
			t.Error(f, p, err)
		}
	}
}

func TestRecordingTrouble(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	// Something that is no folder.
	r.s.set.RecordFolder = song(t, dir, "one", 1, 0.1, 0)
	if a := r.ask(request{Do: "record", On: true}); a["why"] != "record-folder" {
		t.Fatal(a)
	}
	// ffmpeg ends in the middle.
	r.s.set.RecordFolder = dir
	r.must(request{Do: "record", On: true})
	r.play(1)
	r.s.recorder.cmd.Process.Kill()
	for range 100 {
		r.play(0.1)
		if r.s.recorder == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if n := r.said("record-failed"); len(n) != 1 || n[0].Why != "recorder" || !n[0].Urgent {
		t.Fatal(n)
	}
	r.must(request{Do: "record", On: true}) // and it can begin anew
	r.must(request{Do: "record"})
}

// With the setting, a recording lasts as long as the broadcast. One that the
// person began goes on.
func TestEveryBroadcastIsRecorded(t *testing.T) {
	r := newRig(t)
	r.s.aside = func(work func()) { go work() }
	r.s.set.RecordFolder = t.TempDir()
	v := newServer(t, taken, taken)
	r.station(v, "hush")
	r.must(request{Do: "set", Settings: []byte(`{"record_on_air": true}`)})
	r.must(request{Do: "broadcast", On: true})
	r.until("recording")
	r.until("stream-on")
	r.must(request{Do: "broadcast"})
	r.s.tick()
	if n := r.until("recorded"); !strings.HasSuffix(n.File, ".mp3") {
		t.Fatal(n)
	}
	r.must(request{Do: "record", On: true})
	r.must(request{Do: "broadcast", On: true})
	r.must(request{Do: "broadcast"})
	r.s.tick()
	if r.s.recorder == nil {
		t.Fatal("the person's own recording was ended")
	}
	r.must(request{Do: "record"})
	r.until("recorded")
}

// When the engine is ended, the file is whole.
func TestARecordingIsFinishedAtTheEnd(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.s.set.RecordFolder = dir
	r.s.aside = func(work func()) { go work() }
	r.s.now = time.Now
	r.s.mix.patient = false
	go r.s.Run()
	r.s.post <- func() { r.s.record(false) }
	time.Sleep(1500 * time.Millisecond)
	r.s.post <- func() { r.s.over = true }
	<-r.s.mix.stopped
	files, _ := filepath.Glob(filepath.Join(dir, "*.mp3"))
	if len(files) != 1 {
		t.Fatal(files)
	}
	if p, err := Probe(files[0]); err != nil || p.Length < 1 {
		t.Fatal(p, err)
	}
}
