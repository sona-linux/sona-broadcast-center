package main

import "testing"

// Sona Media Center takes the place of a song. The listeners hear it, and the
// person, who hears it from itself, does not hear it twice.
func TestMediaCenterOnTheAir(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.s.set.Fade = 1
	r.playing = 0.2
	r.add(song(t, dir, "one", 60, 0.1, 0), song(t, dir, "two", 60, 0.3, 0))
	r.must(request{Do: "set-jingle", Key: 1, Path: song(t, dir, "jingle", 1, 0.01, 0)})
	r.must(request{Do: "next"})
	r.play(2)
	on := r.seconds()
	r.must(request{Do: "media-center", On: true})
	if a := r.s.airNow(); a["media_center"] != true || a["line"] != nil {
		t.Errorf("the window is told %v", a)
	}
	r.play(3)
	voice := r.seconds()
	r.must(request{Do: "microphone", On: true})
	r.play(2)
	quiet := r.seconds()
	r.must(request{Do: "microphone", On: false})
	r.play(1)
	rings := r.seconds()
	r.must(request{Do: "jingle", Key: 1})
	r.play(2)
	next := r.seconds()
	r.must(request{Do: "next"})
	r.play(3)

	p := func(name string, from, to, level float64) { t.Helper(); steady(t, name, r.program, from, to, level) }
	p("Media Center after the song", on+1.1, voice, 0.2)
	p("the voice over it", voice+0.3, quiet, 0.05+0.2*0.25)
	p("Media Center after the voice", quiet+0.3, rings, 0.2)
	p("the jingle over it", rings, rings+1, 0.21)
	p("the next song in its place", next+1.1, r.seconds(), 0.3)
	steady(t, "the monitor with Media Center on the air", r.monitor, on+1.1, rings, 0)
	if r.s.mediaOn || r.s.mix.media != nil {
		t.Error("Media Center is still on the air beside the song")
	}
	if n := r.said("media-silent"); len(n) != 0 {
		t.Error("Media Center was called silent while it played")
	}
}

func TestMediaCenterOffTheAir(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.s.set.Fade = 1
	r.playing = 0.2
	r.add(song(t, dir, "one", 60, 0.1, 0), song(t, dir, "two", 60, 0.3, 0))

	// By its own key: then it is silent, and that is said.
	r.must(request{Do: "media-center", On: true})
	r.play(1)
	r.must(request{Do: "media-center"})
	off := r.seconds()
	r.play(7)
	steady(t, "the program after Media Center", r.program, off+1.1, r.seconds(), 0)
	if len(r.said("quiet")) != 1 {
		t.Error("nobody said that nothing is playing")
	}

	// Everything stops at once, and there was something to stop.
	r.must(request{Do: "media-center", On: true})
	r.play(1)
	r.must(request{Do: "stop", Now: true})
	off = r.seconds()
	r.play(1)
	steady(t, "the program after the stop", r.program, off, r.seconds(), 0)

	// The talk key: Media Center goes and the microphone opens, then the song.
	r.must(request{Do: "media-center", On: true})
	r.must(request{Do: "microphone", On: true}) // talking over it
	r.play(1)
	if a := r.must(request{Do: "talk"}); a["talking"] != true {
		t.Error("the talk key ended the talking while Media Center was still on the air")
	}
	off = r.seconds()
	r.play(2)
	steady(t, "the voice alone", r.program, off+1.1, r.seconds(), 0.05)
	if a := r.must(request{Do: "talk"}); a["talking"] != false || r.s.cur == nil {
		t.Error("the talk key did not bring the song")
	}
}

func TestMediaCenterTrouble(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.add(song(t, dir, "one", 200, 0.1, 0))
	r.must(request{Do: "next"})
	r.play(1)

	// It is not open: the song goes on.
	r.closed = true
	if a := r.ask(request{Do: "media-center", On: true}); a["why"] != "no-media-center" {
		t.Errorf("without Media Center the answer is %v", a)
	}
	at := r.seconds()
	r.play(1)
	steady(t, "the song", r.program, at, r.seconds(), 0.1)

	// Nothing plays in it. That is said once, until something does.
	r.closed = false
	r.must(request{Do: "media-center", On: true})
	r.play(20)
	if n := len(r.said("media-silent")); n != 1 {
		t.Errorf("the silence was told %d times", n)
	}
	r.said("") // forget it
	r.playing = 0.2
	r.play(1)
	r.playing = 0
	r.play(10)
	if n := len(r.said("media-silent")); n != 1 {
		t.Errorf("the second silence was told %d times", n)
	}

	// Its output was made anew: it is taken again, and nobody has to know.
	r.playing = 0.2
	r.media.dead.Store(true)
	r.play(2)
	if !r.s.mediaOn || len(r.said("media-lost")) != 0 {
		t.Error("Media Center was not taken again")
	}
	// With no window it stays on the air.
	delete(r.s.windows, r.window)
	r.s.aloneSince = r.s.now()
	r.play(70)
	if r.s.over || !r.s.mediaOn {
		t.Error("the show ended with the window while Media Center was on the air")
	}
	r.s.windows[r.window] = true

	// It was closed.
	r.closed = true
	r.media.dead.Store(true)
	r.play(1)
	if len(r.said("media-lost")) != 1 || r.s.mediaOn {
		t.Error("nobody said that Media Center is gone")
	}
}
