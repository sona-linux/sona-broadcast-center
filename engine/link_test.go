package main

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// far is a window at the other end of a real socket.
type far struct {
	t    *testing.T
	conn net.Conn
	in   chan map[string]any
	id   float64
}

func connect(t *testing.T, socket string) *far {
	t.Helper()
	conn, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	f := &far{t: t, conn: conn, in: make(chan map[string]any, 1000)}
	go func() {
		defer close(f.in)
		in := bufio.NewReader(conn)
		for {
			b, err := in.ReadBytes('\n')
			if err != nil {
				return
			}
			var m map[string]any
			json.Unmarshal(b, &m)
			f.in <- m
		}
	}()
	return f
}

// until reads what comes until something is as wanted.
func (f *far) until(what string, right func(m map[string]any) bool) map[string]any {
	f.t.Helper()
	late := time.After(20 * time.Second)
	for {
		select {
		case m, ok := <-f.in:
			if !ok {
				f.t.Fatalf("the engine hung up before %s", what)
			}
			if right(m) {
				return m
			}
		case <-late:
			f.t.Fatalf("%s never came", what)
		}
	}
}

func (f *far) ask(asked map[string]any) map[string]any {
	f.t.Helper()
	f.id++
	asked["id"] = f.id
	b, _ := json.Marshal(asked)
	f.conn.Write(append(b, '\n'))
	return f.until("the answer to "+asked["do"].(string), func(m map[string]any) bool { return m["id"] == f.id })
}

// The real loop and a real socket, and two windows one after the other. No
// sound card: the clock sets the pace.
func TestTheShowGoesOnWithoutAWindow(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	socket := filepath.Join(dir, "s")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	s := NewShow(NewMixer(), filepath.Join(dir, "settings.json"), filepath.Join(dir, "show.json"))
	s.Load()
	ended := make(chan struct{})
	go s.Serve(l)
	go func() { s.Run(); close(ended) }()

	w := connect(t, socket)
	hello := w.ask(map[string]any{"do": "hello"})
	if hello["protocol"] != float64(Protocol) || len(hello["order"].(map[string]any)["lines"].([]any)) != 0 {
		t.Fatalf("greeted with %v", hello)
	}
	files := []string{song(t, dir, "one", 1.5, 0.1, 0), song(t, dir, "two", 60, 0.2, 0)}
	if a := w.ask(map[string]any{"do": "add", "paths": files}); a["added"] != 2.0 {
		t.Fatalf("answered %v", a)
	}
	w.ask(map[string]any{"do": "next"})
	w.until("the clock of the song", func(m map[string]any) bool {
		air, _ := m["air"].(map[string]any)
		at, _ := air["position"].(float64)
		return at > 0.3
	})
	w.conn.Close() // The window crashes.
	time.Sleep(2 * time.Second)

	w = connect(t, socket)
	hello = w.ask(map[string]any{"do": "hello"})
	air := hello["air"].(map[string]any)
	second := hello["order"].(map[string]any)["lines"].([]any)[1].(map[string]any)
	if air["line"] != second["id"] || second["state"] != "air" {
		t.Fatalf("after the crash there is %v on the air, and the second song is %v", air, second)
	}
	var told []string
	for _, n := range hello["notes"].([]any) {
		told = append(told, n.(map[string]any)["what"].(string))
	}
	if !slices.Equal(told, []string{"started", "started"}) {
		t.Errorf("a new window hears of %v", told)
	}

	w.conn.Write([]byte("this is not JSON\n"))
	w.until("the answer to nonsense", func(m map[string]any) bool { return m["why"] == "not-understood" })
	if a := w.ask(map[string]any{"do": "dance"}); a["why"] != "not-understood" {
		t.Errorf("answered %v", a)
	}
	w.ask(map[string]any{"do": "quit"})
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the engine did not end")
	}
	if b, err := os.ReadFile(filepath.Join(dir, "show.json")); err != nil || len(b) < 100 {
		t.Errorf("the show was not kept: %v", err)
	}
}

func TestPlaylists(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "sub"), 0o755)
	list := filepath.Join(dir, "list.m3u")
	os.WriteFile(list, []byte("\ufeff#EXTM3U\r\n#EXTINF:215,Some One - A Song\r\nsub/a song.mp3\r\n\r\n"+
		"#EXTINF:-1,Only a name\r\n/music/b.ogg\r\nfile:///music/c%20d.flac\r\n"), 0o644)
	got, err := ReadPlaylist(list)
	if err != nil {
		t.Fatal(err)
	}
	want := []Track{{filepath.Join(dir, "sub/a song.mp3"), "A Song", "Some One", 215, "", nil},
		{"/music/b.ogg", "Only a name", "", 0, "", nil}, {"/music/c d.flac", "c d", "", 0, "", nil}}
	for i, w := range want {
		if i >= len(got) || *got[i] != w {
			t.Fatalf("read %+v", got[i])
		}
	}
	again := filepath.Join(dir, "again.m3u8")
	if err := WritePlaylist(again, got); err != nil {
		t.Fatal(err)
	}
	back, err := ReadPlaylist(again)
	if err != nil || len(back) != 3 || *back[0] != want[0] || back[2].Path != want[2].Path {
		t.Fatalf("written and read again: %+v, %v", back[0], err)
	}
}

func TestATalkBreakInAPlaylist(t *testing.T) {
	t.Parallel()
	list := filepath.Join(t.TempDir(), "show.m3u8")
	want := []*Track{{Path: "/a.mp3", Title: "a"}, {Title: "Talk break"}, {Path: "/b.mp3", Title: "b"}}
	if err := WritePlaylist(list, want); err != nil {
		t.Fatal(err)
	}
	got, err := ReadPlaylist(list)
	if err != nil || len(got) != 3 || !got[1].isBreak() || got[2].Title != "b" {
		t.Fatal(got, err)
	}
}

func TestFoldersInTheOrderOfTheirNames(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, n := range []string{"10 ten.mp3", "2 two.mp3", "Cover.jpg", "1 one.MP3", "b.ogg", "A.ogg"} {
		os.WriteFile(filepath.Join(dir, n), nil, 0o644)
	}
	var names []string
	for _, p := range expand([]string{dir}) {
		names = append(names, filepath.Base(p))
	}
	if want := []string{"1 one.MP3", "2 two.mp3", "10 ten.mp3", "A.ogg", "b.ogg"}; !slices.Equal(names, want) {
		t.Fatalf("in the order %q", names)
	}
}
