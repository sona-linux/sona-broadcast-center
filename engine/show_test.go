package main

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func (r *rig) titles() string {
	var names []string
	for i, l := range r.s.lines {
		name := l.Title
		if i == r.s.pos {
			name = ">" + name
		}
		if r.s.cur != nil && r.s.cur.line == l {
			name = "*" + name
		}
		names = append(names, name)
	}
	if r.s.pos == len(r.s.lines) {
		names = append(names, ">")
	}
	return strings.Join(names, " ")
}

func (r *rig) line(title string) int64 {
	for _, l := range r.s.lines {
		if l.Title == title {
			return l.ID
		}
	}
	r.t.Fatalf("%s is not in the running order", title)
	return 0
}

func (r *rig) order(want string) {
	r.t.Helper()
	if got := r.titles(); got != want {
		r.t.Fatalf("the running order is %q, and should be %q", got, want)
	}
}

func (r *rig) add(paths ...string) {
	r.t.Helper()
	var last int64
	if n := len(r.s.lines); n > 0 {
		last = r.s.lines[n-1].ID
	}
	r.must(request{Do: "add", Paths: paths, After: last})
}

// The whole of a short show: what is on the air, frame by frame.
func TestAShow(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.add(song(t, dir, "one", 6, 0.1, 0), song(t, dir, "two", 6, 0.2, 0), song(t, dir, "three", 4, 0.3, 0))
	r.must(request{Do: "set-jingle", Key: 1, Path: song(t, dir, "jingle", 1, 0.01, 0)})
	r.settle()
	r.play(1)
	steady(t, "the program before the show", r.program, 0, 1, 0)
	r.must(request{Do: "next"})
	begin := r.seconds()
	r.play(2)
	pressed := r.seconds()
	if a := r.must(request{Do: "jingle", Key: 1}); a["started"] != true {
		t.Fatal("the jingle did not start")
	}
	r.play(5)
	opened := r.seconds()
	r.must(request{Do: "microphone", On: true})
	r.play(2)
	closed := r.seconds()
	r.must(request{Do: "microphone", On: false})
	r.play(8)

	p := func(name string, from, to, level float64) { t.Helper(); steady(t, name, r.program, from, to, level) }
	p("the first song", begin, pressed, 0.1)
	p("the first song and the jingle", pressed, pressed+1, 0.11)
	p("the first song after the jingle", pressed+1, begin+6, 0.1)
	// The second song begins in the very frame after the last one of the first.
	p("the second song", begin+6, opened, 0.2)
	p("the voice over the lowered music", opened+0.3, closed, 0.05+0.2*0.25)
	p("the second song after the voice", closed+0.3, begin+12, 0.2)
	p("the third song", begin+12, begin+16, 0.3)
	p("the end", begin+16, r.seconds(), 0)

	// The person hears the music, and not their own voice.
	steady(t, "the monitor while the microphone is open", r.monitor, opened+0.3, closed, 0.2*0.25)
	steady(t, "the monitor with the jingle", r.monitor, pressed, pressed+1, 0.11)
}

// A file with one side is as loud as in its file, on both sides. One with more
// than two is brought down to two.
func TestOneSideAndMany(t *testing.T) {
	t.Parallel()
	for sides, layout := range map[int]string{1: "mono", 2: "stereo", 6: "5.1"} {
		path := filepath.Join(t.TempDir(), "x.wav")
		level := strings.Repeat("|0.2", sides)[1:]
		out, err := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i",
			"aevalsrc="+level+":s=48000:d=1:c="+layout, "-c:a", "pcm_f32le", path).CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
		s, err := readAll(path, 0)
		if err != nil || len(s) != Rate*Channels {
			t.Fatalf("%s: %d samples, %v", layout, len(s), err)
		}
		if sides <= 2 && !(near(float64(s[1000]), 0.2) && near(float64(s[1001]), 0.2)) {
			t.Errorf("%s is played at %v and %v", layout, s[1000], s[1001])
		}
	}
}

func TestWhatTheWindowIsTold(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.add(song(t, dir, "one", 3, 0.1, 0), song(t, dir, "two", 3, 0.2, 0))
	r.said("")
	r.must(request{Do: "next"})
	started := r.said("started")
	if len(started) != 1 || started[0].Track.Title != "one" || started[0].Next.Title != "two" {
		t.Fatalf("told: %+v", started)
	}
	r.said("")
	r.play(4)
	if n := r.said("started"); len(n) != 1 || n[0].Track.Title != "two" || n[0].Next != nil {
		t.Fatalf("told: %+v", n)
	}
	r.play(4)
	if n := r.said("finished"); len(n) != 1 || n[0].Track.Title != "two" || n[0].Next != nil {
		t.Fatalf("told: %+v", n)
	}
	last := r.messages[len(r.messages)-1]
	if last["event"] != "air" || last["air"].(map[string]any)["line"] != nil {
		t.Fatalf("the window still shows a song on the air: %v", last)
	}
	for _, l := range r.s.lines {
		if l.State != "played" || l.At.IsZero() {
			t.Errorf("%s has the state %q", l.Title, l.State)
		}
	}
}

func TestTheNextSongStartsWhereTheSoundEnds(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.add(song(t, dir, "silent-end", 4, 0.1, 5), song(t, dir, "two", 3, 0.2, 0))
	r.must(request{Do: "next"})
	r.play(8)
	steady(t, "the first song", r.program, 0, 4, 0.1)
	steady(t, "the second song", r.program, 4.06, 7, 0.2)
}

func TestOverlap(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.must(request{Do: "set", Settings: []byte(`{"overlap": 2}`)})
	r.add(song(t, dir, "one", 6, 0.1, 0), song(t, dir, "two", 6, 0.2, 0))
	r.must(request{Do: "next"})
	r.play(9)
	steady(t, "the first song", r.program, 0, 4, 0.1)
	if mid := float64(r.program[5*Rate]); math.Abs(mid-0.25) > 0.001 {
		t.Errorf("in the middle of the overlap there is %.4f", mid)
	}
	steady(t, "the second song", r.program, 6.01, 9, 0.2)
}

func TestByHand(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.must(request{Do: "automatic", On: false})
	r.add(song(t, dir, "one", 30, 0.1, 0), song(t, dir, "two", 3, 0.2, 0))
	r.must(request{Do: "next"})
	r.said("")
	r.play(21)
	if n := r.said("ends-soon"); len(n) != 1 || math.Abs(n[0].Seconds-10) > 0.3 || n[0].Next.Title != "two" {
		t.Fatalf("before the end the window was told %+v", n)
	}
	steady(t, "the program while the person is warned", r.program, 0, 21, 0.1)
	r.play(10)
	if n := r.said("finished"); len(n) != 1 || n[0].Next == nil || n[0].Next.Title != "two" {
		t.Fatalf("at the end the window was told %+v", n)
	}
	r.play(6)
	if n := r.said("quiet"); len(n) != 1 {
		t.Fatalf("the silence was told %d times", len(n))
	}
	steady(t, "the program after the first song", r.program, 30, r.seconds(), 0)
	r.order("one >two")
	r.must(request{Do: "next"})
	r.order("one *two >")
}

// Before the end of every song the person hears two beeps, and the listeners
// don't. Words come only where the person has to do something.
func TestTheBeepBeforeTheEnd(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.add(song(t, dir, "one", 30, 0.1, 0), song(t, dir, "two", 30, 0.2, 0), "", song(t, dir, "short", 15, 0.3, 0))
	beeps := func(from, to float64) (at []float64) {
		quiet := from - 1
		for i := int(from * Rate); i < int(to*Rate); i++ {
			if math.Abs(float64(r.cue[i])) > 0.1 {
				if now := float64(i) / Rate; now-quiet > 0.05 {
					at = append(at, now)
					quiet = now
				} else {
					quiet = now
				}
			}
		}
		return at
	}
	r.must(request{Do: "next"})
	r.said("")
	r.play(29)
	if at := beeps(0, 29); len(at) != 2 || math.Abs(at[0]-20) > 0.3 {
		t.Fatal("before a song that another follows it beeped at", at)
	}
	if n := r.said("ends-soon"); len(n) != 0 {
		t.Fatal("words where nothing is to do", n)
	}
	r.play(30)
	if at := beeps(29, 59); len(at) != 2 || math.Abs(at[0]-50) > 0.3 {
		t.Fatal("before a talk break it beeped at", at)
	}
	if n := r.said("ends-soon"); len(n) != 1 {
		t.Fatal("before a talk break it said", n)
	}
	steady(t, "the program under the beeps", r.program, 0, 29.9, 0.1)
	steady(t, "the program under the beeps", r.program, 30.1, 59, 0.2)
	// Nothing for a song that is hardly longer than the warning, and nothing at 0.
	r.play(3)
	r.must(request{Do: "next"})
	from := r.seconds()
	r.play(14)
	if at := beeps(from, from+14); len(at) != 0 {
		t.Fatal("a short song beeped at", at)
	}
	// A minute before the end, also in a song of less than two.
	r.must(request{Do: "set", Settings: []byte(`{"end_warning": 60}`)})
	r.add(song(t, dir, "long", 100, 0.1, 0))
	r.must(request{Do: "play", Line: r.line("long")})
	from = r.seconds()
	r.play(99)
	if at := beeps(from, from+99); len(at) != 2 || math.Abs(at[0]-from-40) > 0.3 {
		t.Fatal("a minute before the end it beeped at", at, "from", from)
	}
	r.must(request{Do: "set", Settings: []byte(`{"end_warning": 0}`)})
	r.must(request{Do: "play", Line: r.line("one")})
	from = r.seconds()
	r.play(29)
	if at := beeps(from, from+29); len(at) != 0 {
		t.Fatal("switched off, it beeped at", at)
	}
}

func TestPlayNowAndStop(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.add(song(t, dir, "one", 20, 0.1, 0), song(t, dir, "two", 20, 0.2, 0), song(t, dir, "three", 20, 0.3, 0))
	r.must(request{Do: "next"})
	r.play(1)
	r.must(request{Do: "play", Line: r.line("three")})
	r.order("one two *three >")
	r.play(3)
	steady(t, "the third song", r.program, 2.6, 4, 0.3)
	r.must(request{Do: "stop"})
	at := r.seconds()
	r.play(4)
	steady(t, "the program after the stop", r.program, at+1.6, at+4, 0)
	if a := r.ask(request{Do: "stop"}); a["why"] != "quiet" {
		t.Errorf("a stop of nothing is answered %v", a)
	}
	if a := r.ask(request{Do: "next"}); a["why"] != "end" {
		t.Errorf("a next at the end is answered %v", a)
	}
	if len(r.said("quiet")) != 0 {
		t.Error("the person stopped the show, and was told that nothing is on the air")
	}
	r.must(request{Do: "play", Line: r.line("two")})
	r.must(request{Do: "stop", Now: true})
	at = r.seconds()
	r.play(1)
	steady(t, "the program after a stop at once", r.program, at+0.03, at+1, 0)
}

func TestListeningAhead(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.add(song(t, dir, "one", 30, 0.1, 0), song(t, dir, "two", 20, 0.2, 0))
	r.must(request{Do: "next"})
	r.play(1)
	r.must(request{Do: "listen", Line: r.line("two")})
	r.play(3)
	steady(t, "the program while the person listens ahead", r.program, 0, r.seconds(), 0.1)
	steady(t, "what the person listens to", r.cue, 1.1, r.seconds(), 0.2)
	steady(t, "the show, for the person", r.monitor, 1.5, r.seconds(), 0.03)
	if a := r.must(request{Do: "listen-by", By: 5}); math.Abs(a["position"].(float64)-8) > 0.1 {
		t.Errorf("five seconds on is %v", a["position"])
	}
	if a := r.must(request{Do: "listen-by", By: -60}); a["position"].(float64) != 0 {
		t.Errorf("a minute back is %v", a["position"])
	}
	r.must(request{Do: "listen", Line: r.line("two"), From: -15})
	if at := r.s.listening.voice.Position(); at != 5 {
		t.Errorf("the last 15 seconds begin at %v", at)
	}
	r.must(request{Do: "listen-stop"})
	at := r.seconds()
	r.play(1)
	steady(t, "what the person listens to, after the stop", r.cue, at+0.1, at+1, 0)
	steady(t, "the show, for the person, after the stop", r.monitor, at+0.3, at+1, 0.1)
	r.must(request{Do: "listen", Line: r.line("two"), From: -1})
	r.play(2)
	if len(r.said("listen-over")) != 1 {
		t.Error("the end of what is listened to was not told")
	}
	r.must(request{Do: "listen", Line: r.line("two")})
	r.must(request{Do: "next"})
	if r.s.listening != nil {
		t.Error("a song that goes on the air is still listened to")
	}
}

func TestJingles(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	short, long := song(t, dir, "short", 2, 0.1, 0), song(t, dir, "long", 25, 0.2, 0)
	r.must(request{Do: "set-jingle", Key: 1, Path: short})
	r.must(request{Do: "set-jingle", Key: 24, Path: long})
	r.settle()
	if r.s.jingles[1].sound == nil || r.s.jingles[24].sound != nil {
		t.Error("only a short jingle belongs in memory")
	}
	r.must(request{Do: "jingle", Key: 1})
	r.must(request{Do: "jingle", Key: 24})
	r.play(1)
	steady(t, "both jingles", r.program, 0, 1, 0.3)
	if a := r.must(request{Do: "jingle", Key: 24}); a["started"] != false {
		t.Error("the second press did not stop the jingle")
	}
	r.play(0.9)
	steady(t, "the short one alone", r.program, 1.3, 1.8, 0.1)
	if a := r.ask(request{Do: "jingle", Key: 5}); a["why"] != "empty" {
		t.Errorf("a key with nothing on it is answered %v", a)
	}
	// Another file with the same name is played as it is now.
	r.play(1)
	song(t, dir, "short", 3, 0.4, 0)
	os.Chtimes(short, time.Now(), time.Now().Add(time.Hour))
	at := r.seconds()
	r.must(request{Do: "jingle", Key: 1})
	r.play(1)
	steady(t, "the changed jingle", r.program, at, at+1, 0.4)
	os.Remove(long)
	if a := r.ask(request{Do: "jingle", Key: 24}); a["why"] != "missing" || !r.s.jingles[24].Missing {
		t.Errorf("a jingle that is gone is answered %v", a)
	}
}

func TestMicrophoneTrouble(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.add(song(t, dir, "one", 200, 0.1, 0))
	r.must(request{Do: "next"})
	r.must(request{Do: "microphone", On: true})
	r.play(125)
	if n := r.said("mic-long"); len(n) != 1 || math.Abs(n[0].Seconds-120) > 1 {
		t.Errorf("the open microphone was told as %+v", n)
	}
	if len(r.said("mic-silent")) != 0 {
		t.Error("a microphone that works was called silent")
	}
	r.mic.dead.Store(true) // It is unplugged.
	r.play(0.5)
	if len(r.said("mic-again")) != 1 || !r.s.micOn {
		t.Error("a microphone that stopped was not tried again")
	}
	r.mic.dead.Store(true)
	r.play(0.5)
	if len(r.said("mic-lost")) != 1 || r.s.micOn {
		t.Error("a microphone that is gone is still open")
	}
	at := r.seconds()
	r.play(1)
	steady(t, "the music after the microphone was lost", r.program, at, at+1, 0.1)

	// The computer's own choice goes away: its recorder only waits.
	r.must(request{Do: "microphone", On: true})
	r.play(1)
	r.unplugged = true
	r.play(2)
	if n := r.said("mic-lost"); len(n) != 0 || !r.s.micOn {
		t.Error("a microphone that stopped was not tried again")
	}
	r.play(1.5)
	if len(r.said("mic-lost")) != 1 || len(r.said("mic-again")) != 0 || r.s.micOn {
		t.Error("nobody said that the microphone is gone")
	}
	r.unplugged = false

	r.voice = 0
	r.must(request{Do: "microphone", On: true})
	r.play(4)
	if len(r.said("mic-silent")) != 1 {
		t.Error("nobody said that the microphone gives only silence")
	}

	// The window crashes with the microphone open: nobody could close it.
	delete(r.s.windows, r.window)
	r.s.aloneSince = r.s.now()
	r.play(4)
	if r.s.micOn {
		t.Error("the microphone is still open with no window to close it")
	}
	if r.s.cur == nil {
		t.Error("the music ended with the window")
	}
}

func TestTheRunningOrder(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.must(request{Do: "automatic", On: false})
	for i, name := range []string{"a", "b", "c", "d"} {
		r.add(song(t, dir, name, 2, 0.1*float64(i+1), 0))
	}
	r.order(">a b c d")
	move := func(title string, by float64) string {
		a := r.ask(request{Do: "move", Line: r.line(title), By: by})
		if a["ok"] == true {
			return "ok"
		}
		return a["why"].(string)
	}
	check := func(got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("answered %q, and should be %q", got, want)
		}
	}
	check(move("a", -1), "edge")
	check(move("d", 1), "edge")
	check(move("a", 1), "ok")
	r.order(">b a c d")
	r.must(request{Do: "next"})
	r.order("*b >a c d")
	check(move("b", 1), "on-air")
	check(move("a", -1), "edge") // It would not be heard above the song on the air.
	check(move("d", -1), "ok")
	r.order("*b >a d c")
	r.must(request{Do: "play-next", Line: r.line("c")})
	r.order("*b >c a d")
	check(r.ask(request{Do: "remove", Lines: []int64{r.line("b")}})["why"].(string), "on-air")
	r.must(request{Do: "remove", Lines: []int64{r.line("c")}})
	r.order("*b >a d")
	r.play(3)
	r.order("b >a d")
	r.must(request{Do: "play-next", Line: r.line("b")}) // once more
	r.order(">b a d")
	if r.s.lines[0].State != "" {
		t.Error("a line that plays again is still called played")
	}
	// New songs never go where they would not be heard.
	r.must(request{Do: "next"})
	r.must(request{Do: "next"})
	r.order("b *a >d")
	r.must(request{Do: "add", Paths: []string{song(t, dir, "new", 1, 0.1, 0)}, After: r.line("b")})
	r.order("b *a >new d")
	r.must(request{Do: "clear"})
	r.order("*a >")
}

func TestUndo(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.must(request{Do: "automatic", On: false})
	for _, name := range []string{"a", "b", "c"} {
		r.add(song(t, dir, name, 2, 0.1, 0))
	}
	r.must(request{Do: "remove", Lines: []int64{r.line("b")}})
	r.order(">a c")
	if a := r.must(request{Do: "undo"}); a["what"] != "remove" {
		t.Errorf("undone: %v", a)
	}
	r.order(">a b c")

	// What has gone on the air meanwhile stays, and nothing else is skipped.
	r.must(request{Do: "play-next", Line: r.line("c")})
	r.order(">c a b")
	r.must(request{Do: "next"})
	r.must(request{Do: "undo"})
	r.order("*c >a b")

	r.must(request{Do: "remove", Lines: []int64{r.line("a")}})
	r.must(request{Do: "next"})
	r.order("c *b >")
	r.must(request{Do: "undo"})
	r.order("c *b >a")

	list := filepath.Join(dir, "saved.m3u8")
	r.must(request{Do: "save", Path: list})
	r.must(request{Do: "clear"})
	r.must(request{Do: "undo"})
	r.order("c *b >a")
	r.must(request{Do: "open", Path: list, Replace: true})
	r.order("*b >c b a")
	r.must(request{Do: "undo"})
	r.order("c *b >a")
	for range 3 {
		r.must(request{Do: "undo"}) // the three songs that were added
	}
	if a := r.ask(request{Do: "undo"}); a["why"] != "nothing" {
		t.Errorf("with nothing to undo, the answer is %v", a)
	}
	if !slices.Contains(r.s.lines, r.s.cur.line) {
		t.Error("the song on the air was undone")
	}
}

func TestSongsThatAreNotThere(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	one, two, three := song(t, dir, "one", 20, 0.1, 0), song(t, dir, "two", 2, 0.2, 0), song(t, dir, "three", 2, 0.3, 0)
	text := filepath.Join(dir, "text.mp3")
	os.WriteFile(text, []byte("not a song"), 0o644)
	a := r.must(request{Do: "add", Paths: []string{one, text, two, three}})
	if a["added"] != 3.0 || len(a["bad"].([]any)) != 1 {
		t.Errorf("answered %v", a)
	}
	os.Remove(two)
	r.said("")
	r.must(request{Do: "next"})
	r.play(1)
	if n := r.said("next-missing"); len(n) != 1 || n[0].Track.Title != "two" {
		t.Errorf("the missing song was not told ahead: %+v", n)
	}
	r.play(20)
	if n := r.said("left-out"); len(n) != 1 || n[0].Why != "missing" {
		t.Errorf("told: %+v", n)
	}
	r.order("one two *three >")
	steady(t, "the third song, right after the first", r.program, 20, 21, 0.3)

	// Saved and opened again, the missing one is still there, and is found
	// when its drive comes back.
	list := filepath.Join(dir, "saved.m3u8")
	r.must(request{Do: "save", Path: list})
	r.must(request{Do: "stop", Now: true})
	a = r.must(request{Do: "open", Path: list, Replace: true})
	if len(a["bad"].([]any)) != 1 || !r.s.lines[1].Missing || r.s.lines[1].Length != 2 {
		t.Errorf("answered %v, and the line is %+v", a, r.s.lines[1])
	}
	song(t, dir, "two", 5, 0.2, 0)
	r.play(16)
	if r.s.lines[1].Missing || r.s.lines[1].Length != 5 {
		t.Errorf("a file that came back is still missing: %+v", r.s.lines[1])
	}
}

func TestTheShowIsKept(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.add(song(t, dir, "one", 5, 0.1, 0), song(t, dir, "two", 5, 0.2, 0))
	r.must(request{Do: "set-jingle", Key: 3, Path: song(t, dir, "jingle", 1, 0.2, 0)})
	r.must(request{Do: "next"})
	r.play(2)
	again := NewShow(NewMixer(), r.s.settingsFile, r.s.keptFile)
	again.aside = func(work func()) { work() }
	again.Load()
	r2 := &rig{t: t, s: again}
	r2.order("one >two")
	if again.cur != nil || again.lines[0].State != "played" || !again.automatic {
		t.Error("the show did not come back as it was")
	}
	if again.jingles[3] == nil || again.set.UnderVoice != 25 {
		t.Error("the settings did not come back")
	}

	// A file that can't be read is put aside, not lost.
	os.WriteFile(r.s.settingsFile, []byte("{ this is broken"), 0o600)
	broken := NewShow(NewMixer(), r.s.settingsFile, r.s.keptFile)
	broken.aside = again.aside
	broken.Load()
	if len(broken.notes) != 1 || broken.set.UnderVoice != 25 || len(broken.lines) != 2 {
		t.Errorf("after a broken file: %+v, %+v", broken.notes, broken.set)
	}
	if b, err := os.ReadFile(broken.notes[0].Why); err != nil || string(b) != "{ this is broken" {
		t.Error("what was in the broken file is lost")
	}
}

// Cut in one place, pasted in another: several at once, too.
func TestPlacingSeveral(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.must(request{Do: "automatic", On: false})
	var songs []string
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		songs = append(songs, song(t, dir, name, 2, 0.1, 0))
	}
	r.add(songs...)
	place := func(want, order, after string, titles ...string) {
		t.Helper()
		q := request{Do: "place"}
		if after != "" {
			q.After = r.line(after)
		}
		for _, title := range titles {
			q.Lines = append(q.Lines, r.line(title))
		}
		a, got := r.ask(q), "ok"
		if a["ok"] != true {
			got = a["why"].(string)
		}
		if got != want {
			t.Errorf("answered %q, and should be %q", got, want)
		}
		r.order(order)
	}
	place("ok", ">c d a b e", "d", "b", "a") // They keep the order they have.
	place("ok", ">c d b e a", "e", "a")
	place("edge", ">c d b e a", "d", "b")
	place("ok", ">d b e a c", "a", "c")
	place("ok", ">d b a c e", "b", "b", "a", "c")
	r.must(request{Do: "undo"})
	r.order(">d b e a c")
	r.must(request{Do: "next"})
	r.must(request{Do: "next"})
	r.order("d *b >e a c")
	place("on-air", "d *b >e a c", "c", "b", "e")
	place("ok", "*b >e d a c", "e", "d") // It plays once more.
	place("ok", "*b >c e d a", "", "c")
	r.must(request{Do: "next"})
	r.order("b *c >e d a")
	place("ok", "b *c >a e d", "b", "a") // Never where it would not be heard.
	if a := r.ask(request{Do: "place", Lines: []int64{9999}}); a["why"] != "gone" {
		t.Errorf("a line that is gone is answered %v", a)
	}
}

// loud gives the stretches in which something is heard in a mix.
func loud(mix []float32, from, to float64) (parts [][2]float64) {
	last := -1.0
	for i := int(from * Rate); i < int(to*Rate) && i < len(mix); i++ {
		if math.Abs(float64(mix[i])) < 0.01 {
			continue
		}
		now := float64(i) / Rate
		if last < 0 || now-last > 0.02 {
			parts = append(parts, [2]float64{now, now})
		}
		parts[len(parts)-1][1], last = now, now
	}
	return parts
}

// Muted, the person hears nothing of the show, and everyone else all of it.
func TestMute(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.add(song(t, dir, "one", 20, 0.1, 0), song(t, dir, "two", 20, 0.2, 0))
	r.must(request{Do: "next"})
	r.play(2)
	r.must(request{Do: "set", Settings: []byte(`{"muted": true}`)})
	r.play(3)
	steady(t, "what listeners hear", r.program, 0.1, 4.9, 0.1)
	steady(t, "what the person hears", r.monitor, 0.1, 1.9, 0.1)
	steady(t, "the muted show", r.monitor, 2.3, 4.9, 0)
	r.must(request{Do: "listen", Line: r.line("two")})
	from := r.seconds()
	r.play(1)
	steady(t, "listening ahead", r.cue, from+0.3, from+0.9, 0.2)
	r.must(request{Do: "listen-stop"})
	// It stays so when the program ends.
	again := NewShow(NewMixer(), r.s.settingsFile, r.s.keptFile)
	again.Load()
	if !again.set.Muted || !again.mix.muted {
		t.Error("it is not muted after a restart")
	}
	r.must(request{Do: "set", Settings: []byte(`{"muted": false}`)})
	from = r.seconds()
	r.play(1)
	steady(t, "the show that is heard again", r.monitor, from+0.3, from+0.9, 0.1)
	steady(t, "what listeners hear", r.program, 0.1, from+0.9, 0.1)
}

func TestProgressBeeps(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.must(request{Do: "set", Settings: []byte(`{"end_warning": 0, "muted": true}`)})
	r.add(song(t, dir, "one", 40, 0.1, 0))
	r.must(request{Do: "next"})
	r.play(11)
	if at := loud(r.cue, 0, 11); len(at) != 0 {
		t.Error("it beeps in the window", at)
	}
	r.must(request{Do: "front"})
	from := r.seconds()
	r.play(16)
	at := loud(r.cue, from, from+16)
	if len(at) != 4 || math.Abs(at[1][0]-at[0][0]-5) > 0.1 || math.Abs(at[3][0]-at[2][0]-5) > 0.1 || at[0][1]-at[0][0] > 0.06 {
		t.Fatal(at)
	}
	steady(t, "the program under the beeps", r.program, 0.1, from+16, 0.1)
	r.must(request{Do: "front", On: true})
	from = r.seconds()
	r.play(6)
	if at := loud(r.cue, from, from+6); len(at) != 0 {
		t.Error("it beeps again in the window", at)
	}
	// Also when the window is closed, and not after the last song.
	r.must(request{Do: "front"})
	r.play(40 - r.seconds() + 0.5)
	from = r.seconds()
	r.play(7)
	at = slices.DeleteFunc(loud(r.cue, from, from+7), func(p [2]float64) bool { return p[1]-p[0] > 0.06 })
	if r.s.cur != nil || len(at) != 0 { // The longer one warns that the show is silent.
		t.Error("it beeps, and nothing plays", at)
	}
	r.must(request{Do: "set", Settings: []byte(`{"progress_beeps": false}`)})
	r.must(request{Do: "play", Line: r.line("one")})
	from = r.seconds()
	r.play(7)
	if at := loud(r.cue, from, from+7); len(at) != 0 {
		t.Error("switched off, it beeps", at)
	}
	if a, b, c := progressPitch(0, 100), progressPitch(50, 100), progressPitch(100, 100); a != 220 || b <= a || c != 1760 {
		t.Error(a, b, c)
	}
	if progressPitch(5, 0) != 440 {
		t.Error("a song of unknown length")
	}
}
