package main

import (
	"os"
	"testing"
)

// The show stops at a talk break, waits as long as it takes, and goes on when
// the person wants it.
func TestTalkBreaks(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.add(song(t, dir, "one", 3, 0.1, 0), "", song(t, dir, "two", 3, 0.2, 0), "", "", song(t, dir, "three", 3, 0.3, 0))
	r.must(request{Do: "next"})
	r.play(4)
	r.order("one Talk break >two Talk break Talk break three")
	if n := r.said("talk-break"); len(n) != 1 || n[0].Next.Title != "two" || n[0].Urgent {
		t.Fatal("at the break it was told", n)
	}
	r.must(request{Do: "microphone", On: true})
	r.play(40)
	if n := r.said("quiet"); len(n) != 0 {
		t.Fatal("it warned while the person talked")
	}
	r.must(request{Do: "microphone"})
	r.must(request{Do: "next"})
	r.play(0.5)
	r.order("one Talk break *two >Talk break Talk break three")
	// Next in the middle of a song goes to the break, not past it.
	r.must(request{Do: "next"})
	r.play(2)
	r.order("one Talk break two Talk break >Talk break three")
	// Nobody talks: after a while that is said.
	r.play(20)
	early := len(r.said("quiet"))
	r.play(15)
	if late := len(r.said("quiet")); early != 0 || late != 1 {
		t.Fatal("silence in a break was told", early, late)
	}
	// Done talking: a second break in a row is passed over.
	r.must(request{Do: "next"})
	r.play(0.5)
	r.order("one Talk break two Talk break Talk break *three >")
}

// It also stops when the song before it can't be played, and with Automatic off.
func TestATalkBreakAfterTrouble(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	gone := song(t, dir, "gone", 3, 0.1, 0)
	r.add(song(t, dir, "one", 3, 0.1, 0), gone, "", song(t, dir, "two", 3, 0.2, 0))
	os.Remove(gone)
	r.must(request{Do: "next"})
	r.play(5)
	r.order("one gone Talk break >two")
}

func TestATalkBreakWithoutAutomatic(t *testing.T) {
	r2, dir := newRig(t), t.TempDir()
	r2.add(song(t, dir, "a", 3, 0.1, 0), "", song(t, dir, "b", 3, 0.2, 0))
	r2.must(request{Do: "automatic"})
	r2.must(request{Do: "next"})
	r2.play(4)
	r2.order("a Talk break >b")
	for _, l := range r2.s.lines {
		if l.Missing {
			t.Fatal(l.Title, "is missing")
		}
	}
	r2.must(request{Do: "clear"})
	r2.add("")
	if a := r2.ask(request{Do: "next"}); a["why"] != "end" {
		t.Fatal(a)
	}
}

// One key for a whole break: in the middle of a song, and at a planned break.
func TestTheTalkKey(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.add(song(t, dir, "one", 30, 0.1, 0), song(t, dir, "two", 3, 0.2, 0), "", song(t, dir, "three", 3, 0.3, 0))
	r.must(request{Do: "next"})
	r.play(2)
	if a := r.must(request{Do: "talk"}); a["talking"] != true {
		t.Fatal(a)
	}
	r.play(3)
	r.order("one >two Talk break three")
	at := r.seconds()
	r.play(1)
	steady(t, "program", r.program, at, at+1, 0.05) // only the voice
	if a := r.must(request{Do: "talk"}); a["talking"] != false || r.s.micOn {
		t.Fatal(a)
	}
	r.play(1)
	r.order("one *two >Talk break three")
	r.play(3)
	r.order("one two Talk break >three")
	r.must(request{Do: "talk"})
	r.play(1)
	r.must(request{Do: "talk"})
	r.play(0.5)
	r.order("one two Talk break *three >")
	// The last one: afterwards nothing follows, and the microphone is closed.
	r.must(request{Do: "talk"})
	r.play(2)
	r.must(request{Do: "talk"})
	if r.s.micOn || r.s.cur != nil {
		t.Fatal("the end of the last break")
	}
	// Without a microphone the music is not stopped.
	r.must(request{Do: "play", Line: r.line("one")})
	r.s.mix.mic = nil
	r.s.mix.openMic = func(string) (*micInput, error) { return nil, errNoMic }
	if a := r.ask(request{Do: "talk"}); a["why"] != "no-microphone" || r.s.cur == nil {
		t.Fatal(a)
	}
}
