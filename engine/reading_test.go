package main

import (
	"fmt"
	"net"
	"path/filepath"
	"testing"
	"time"
)

// events gives what the window was told of a kind, and forgets everything.
func (r *rig) events(kind string) (all []map[string]any) {
	r.said("nothing like it")
	for _, m := range r.messages {
		if m["event"] == kind {
			all = append(all, m)
		}
	}
	r.messages = nil
	return all
}

// How many songs are in what goes into an entry, and how far that is.
func TestScanning(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	longSongs(t, filepath.Join(dir, "A"), 1, "a1", "a2", "a3")
	longSongs(t, filepath.Join(dir, "A", "inside"), 1, "a4")
	longSongs(t, filepath.Join(dir, "B"), 1, "b1")
	list := filepath.Join(dir, "list.m3u8")
	WritePlaylist(list, []*Track{{Path: filepath.Join(dir, "B", "b1.wav"), Title: "b"}, {}, newPlace(RecordHere{})})
	paths := []string{filepath.Join(dir, "A"), list, filepath.Join(dir, "gone"), filepath.Join(dir, "B", "b1.wav")}
	if a := r.ask(request{Do: "scan", Paths: paths}); a["ok"] != true || a["songs"] != 6.0 {
		t.Error(a)
	}
	// Not wanted any more: it ends at once.
	r.s.sayEvery = time.Hour
	r.s.aside = func(work func()) { r.window.scans.Add(1); work() }
	if a := r.ask(request{Do: "scan", Paths: paths}); a["songs"] != 0.0 {
		t.Error(a)
	}
}

func TestHowFarItIs(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	var names []string
	for i := range 12 {
		names = append(names, fmt.Sprint(i))
	}
	longSongs(t, filepath.Join(dir, "A"), 1, names...)
	r.s.do(r.window, &request{ID: 1, Do: "add", Paths: []string{filepath.Join(dir, "A")}})
	r.settle()
	far := r.events("reading")
	if len(far) < 20 {
		t.Fatal(far)
	}
	if last := far[len(far)-1]; last["of"] != 12.0 || last["count"] != 11.0 {
		t.Error(last)
	}
	if far[0]["of"] != nil || far[0]["songs"] == nil {
		t.Error(far[0])
	}
	// In good time nothing is said.
	r.s.sayEvery = time.Hour
	r.must(request{Do: "add", Paths: []string{filepath.Join(dir, "A")}})
	if far := r.events("reading"); len(far) != 0 {
		t.Error(far)
	}
	// A rotation says it too.
	r.s.sayEvery = 0
	r.plan(Entry{Name: "R", Take: takeHours, Paths: []string{filepath.Join(dir, "A")}})
	r.play(0.5)
	if n := r.said("scanning"); len(n) == 0 || n[0].Entry != "R" || n[len(n)-1].Count != 12 {
		t.Error(n)
	}
}

// The window is closed while the files are still read. The show goes on.
func TestAWindowThatLeaves(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	longSongs(t, filepath.Join(dir, "A"), 1, "a", "b")
	here, there := net.Pipe()
	c := &client{conn: here, out: make(chan []byte, 256)}
	go c.write()
	there.Close()
	r.s.windows[c] = true
	done := make(chan bool)
	go func() { r.s.read(c); close(done) }()
	<-done
	r.settle()
	if r.s.windows[c] {
		t.Fatal("it is still there")
	}
	r.s.do(c, &request{ID: 1, Do: "add", Paths: []string{filepath.Join(dir, "A")}})
	r.settle()
	r.order(">a b")
}
