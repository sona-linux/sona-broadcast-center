package main

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// server answers like Icecast, as each test wants. answers are used one after
// the other, the last one again and again.
type server struct {
	l       net.Listener
	asked   chan *http.Request
	titles  chan string
	conns   chan net.Conn
	answers chan string
}

func newServer(t *testing.T, answers ...string) *server {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	v := &server{l: l, asked: make(chan *http.Request, 50), titles: make(chan string, 50),
		conns: make(chan net.Conn, 50), answers: make(chan string, 50)}
	for _, a := range answers {
		v.answers <- a
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		last := ""
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			in := bufio.NewReader(c)
			r, err := http.ReadRequest(in)
			if err != nil {
				c.Close()
				continue
			}
			if r.Method == "GET" {
				v.titles <- r.URL.Query().Get("song")
				io.WriteString(c, "HTTP/1.0 200 OK\r\n\r\n")
				c.Close()
				continue
			}
			select {
			case last = <-v.answers:
			default:
			}
			v.asked <- r
			io.WriteString(c, last)
			if !strings.Contains(last, " 100 ") {
				c.Close()
				continue
			}
			v.conns <- c
			go io.Copy(io.Discard, in)
		}
	}()
	return v
}

const taken = "HTTP/1.1 100 Continue\r\n\r\n"

func (r *rig) station(v *server, password string) {
	r.t.Helper()
	port := v.l.Addr().(*net.TCPAddr).Port
	r.must(request{Do: "station", Password: &password, Settings: []byte(`{"host": "127.0.0.1", "port": ` +
		strconv.Itoa(port) + `, "mount": "live", "name": "My\r\nStation"}`)})
}

// until plays on in real time until something was told.
func (r *rig) until(what string) Note {
	r.t.Helper()
	end := time.Now().Add(15 * time.Second)
	for time.Now().Before(end) {
		r.play(0.05)
		time.Sleep(10 * time.Millisecond)
		if n := r.said(what); len(n) > 0 {
			return n[0]
		}
	}
	r.t.Fatalf("%q was never told", what)
	return Note{}
}

func receive[T any](t *testing.T, c chan T, what string) T {
	t.Helper()
	select {
	case x := <-c:
		return x
	case <-time.After(15 * time.Second):
		t.Fatal("never came: " + what)
		panic("")
	}
}

func TestOnTheAir(t *testing.T) {
	r := newRig(t)
	r.s.aside = func(work func()) { go work() }
	r.s.retryFirst = 50 * time.Millisecond
	for _, why := range []string{"no-station", "no-password"} {
		if a := r.ask(request{Do: "broadcast", On: true}); a["why"] != why {
			t.Fatalf("%v, not %s", a, why)
		}
		r.must(request{Do: "station", Settings: []byte(`{"host": "127.0.0.1"}`)})
	}
	v := newServer(t, taken)
	r.station(v, "hush")
	if a := r.ask(request{Do: "hello"}); a["stream"].(map[string]any)["state"] != "off" {
		t.Fatal(a)
	}
	r.must(request{Do: "broadcast", On: true})
	asked := receive(t, v.asked, "the request")
	user, password, _ := asked.BasicAuth()
	if asked.Method != "PUT" || asked.URL.Path != "/live" || user != "source" || password != "hush" ||
		asked.Header.Get("Ice-Name") != "My  Station" || asked.Header.Get("Content-Type") != "audio/mpeg" {
		t.Fatal(asked)
	}
	r.until("stream-on")
	r.s.lines = nil
	path := song(t, t.TempDir(), "tune", 30, 0.1, 0)
	r.s.add([]string{path}, 0, func(reply) {})
	for len(r.s.lines) == 0 {
		time.Sleep(10 * time.Millisecond)
		r.settle()
	}
	r.must(request{Do: "next"})
	if got := receive(t, v.titles, "the title"); got != "tune" {
		t.Fatal(got)
	}
	// The connection goes, and comes back by itself.
	receive(t, v.conns, "the connection").Close()
	if n := r.until("stream-lost"); !n.Urgent {
		t.Fatal(n)
	}
	r.until("stream-back")
	x := r.s.stream
	r.must(request{Do: "broadcast"})
	receive(t, x.done, "the end")
	if len(r.s.mix.sinks) != 0 {
		t.Fatal("the mixer still sends")
	}
	// Nobody else can read the password, and the settings don't have it.
	dir := filepath.Dir(r.s.settingsFile)
	st, err := os.Stat(filepath.Join(dir, "station-password.json"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatal(st, err)
	}
	if b, _ := os.ReadFile(r.s.settingsFile); strings.Contains(string(b), "hush") {
		t.Fatal(string(b))
	}
	again := NewShow(NewMixer(), r.s.settingsFile, r.s.keptFile)
	again.Load()
	if again.password != "hush" || again.set.Station.Mount != "/live" {
		t.Fatal(again.set.Station)
	}
}

func TestTheStationRefuses(t *testing.T) {
	r := newRig(t)
	v := newServer(t, "HTTP/1.0 401 Authentication Required\r\n\r\n")
	r.station(v, "wrong")
	r.must(request{Do: "broadcast", On: true})
	if n := r.until("stream-refused"); n.Why != "login" {
		t.Fatal(n)
	}
	if r.s.stream != nil {
		t.Fatal("it tries again")
	}
}

// After a cut, Icecast can hold the old connection for some seconds and refuse
// the new one. That is no wrong password.
func TestTheMountIsStillInUse(t *testing.T) {
	r := newRig(t)
	r.s.retryFirst = 50 * time.Millisecond
	busy := "HTTP/1.0 403 Forbidden\r\n\r\nMountpoint in use"
	v := newServer(t, busy, busy, taken)
	r.station(v, "hush")
	r.must(request{Do: "broadcast", On: true})
	if n := r.until("stream-failed"); n.Why != "mount-busy" {
		t.Fatal(n)
	}
	r.until("stream-on")
	r.must(request{Do: "broadcast"})
}

// With nobody at the window and nothing playing, the engine ends after a
// minute, but never while it is on the air.
func TestOnTheAirWithoutAWindow(t *testing.T) {
	r := newRig(t)
	v := newServer(t, taken)
	r.station(v, "hush")
	r.must(request{Do: "broadcast", On: true})
	r.until("stream-on")
	delete(r.s.windows, r.window)
	r.s.aloneSince = r.s.now()
	r.play(aloneFor.Seconds() + 5)
	if r.s.over {
		t.Fatal("it ended on the air")
	}
	r.s.leaveAir()
	r.play(1)
	if !r.s.over {
		t.Fatal("it does not end")
	}
}

func TestNoServer(t *testing.T) {
	r := newRig(t)
	v := newServer(t)
	v.l.Close()
	r.station(v, "hush")
	r.must(request{Do: "broadcast", On: true})
	if n := r.until("stream-failed"); n.Why != "no-answer" {
		t.Fatal(n)
	}
	r.must(request{Do: "broadcast"})
}
