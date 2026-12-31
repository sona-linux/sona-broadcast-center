package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// The way to the radio station: ffmpeg makes MP3, AAC or Opus of the program,
// and it goes to an Icecast server (AzuraCast too) in a plain HTTP PUT request.
// The method is that of Virtual Cables: ffmpeg's own icecast mode refuses some
// mount points, and would need the password on its command line, where every
// program on the computer can see it.

// Station is where the show is sent. The password is kept apart from it.
type Station struct {
	Name        string `json:"name"` // shown to listeners
	Description string `json:"description"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Mount       string `json:"mount"`
	User        string `json:"user"`
	HTTPS       bool   `json:"https"`
	Format      string `json:"format"`  // a key of formats
	Bitrate     int    `json:"bitrate"` // kilobits a second
}

type format struct {
	args   []string
	kind   string // what the server is told it is
	titles bool   // Icecast takes titles from outside only for these
}

var formats = map[string]format{
	"mp3": {[]string{"-ar", "44100", "-c:a", "libmp3lame", "-id3v2_version", "0", "-write_xing", "0", "-f", "mp3"},
		"audio/mpeg", true},
	"aac":  {[]string{"-ar", "44100", "-c:a", "aac", "-f", "adts"}, "audio/aac", true},
	"opus": {[]string{"-c:a", "libopus", "-f", "ogg"}, "application/ogg", false},
}

func (st *Station) tidy() {
	// A setting must not break out of its line in the request.
	for _, f := range []*string{&st.Name, &st.Description, &st.Host, &st.Mount, &st.User} {
		*f = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(*f))
	}
	st.Host = strings.Trim(st.Host, "[]")
	if st.Port < 1 || st.Port > 65535 {
		st.Port = 8000
	}
	if !strings.HasPrefix(st.Mount, "/") {
		st.Mount = "/" + st.Mount
	}
	if st.User == "" {
		st.User = "source"
	}
	if _, known := formats[st.Format]; !known {
		st.Format = "mp3"
	}
	if st.Bitrate < 32 || st.Bitrate > 320 {
		st.Bitrate = 128
	}
}

func (st *Station) address() string { return net.JoinHostPort(st.Host, strconv.Itoa(st.Port)) }

// Why the station can't be reached, as words the window knows.
var (
	errLogin      = errors.New("login")
	errBusy       = errors.New("mount-busy")
	errNoMount    = errors.New("no-mount")
	errNotIcecast = errors.New("not-icecast")
	errClosed     = errors.New("closed")
	errEncoder    = errors.New("encoder")
	errNoStation  = errors.New("no-station")
	errNoPassword = errors.New("no-password")
)

func streamReason(err error) string {
	var dns *net.DNSError
	var slow net.Error
	var record tls.RecordHeaderError
	var unknown x509.UnknownAuthorityError
	var name x509.HostnameError
	var invalid x509.CertificateInvalidError
	switch {
	case errors.As(err, &dns):
		return "no-server-name"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "no-answer"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return "no-network"
	case errors.As(err, &record), errors.As(err, &unknown), errors.As(err, &name), errors.As(err, &invalid):
		return "encryption"
	case errors.As(err, &slow) && slow.Timeout():
		return "too-slow"
	case errors.Is(err, io.EOF), errors.Is(err, net.ErrClosed), errors.Is(err, syscall.EPIPE),
		errors.Is(err, syscall.ECONNRESET):
		return "closed"
	}
	return err.Error()
}

const (
	stationWait = 10 * time.Second // for an answer, and for the server to take sound
	retryFirst  = 2 * time.Second
	retryMost   = time.Minute
	steadyAfter = 10 * time.Second // a connection that held so long worked
)

// sink is a copy of the program for a stream. It holds ten seconds, for a
// network that stalls. When it is full, sound is lost for the listeners, but
// the show itself never waits.
type sink struct {
	blocks chan []byte
	lost   atomic.Int64
}

func (m *Mixer) addSink() *sink {
	k := &sink{blocks: make(chan []byte, 10*Rate/BlockFrames)}
	m.mu.Lock()
	m.sinks = append(m.sinks, k)
	m.mu.Unlock()
	return k
}

func (m *Mixer) dropSink(k *sink) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, o := range m.sinks {
		if o == k {
			m.sinks = append(m.sinks[:i:i], m.sinks[i+1:]...)
			return
		}
	}
}

// Stream sends the show to the station, and keeps at it until it is stopped or
// the station refuses the password.
type Stream struct {
	station  Station
	password string
	mix      *Mixer
	report   func(state, why string) // "on", "retrying" or "refused"
	ctx      context.Context
	stop     context.CancelFunc
	done     chan struct{}
	lost     atomic.Int64 // blocks that the listeners did not get
	first    time.Duration

	// These belong to the show.
	state, why string
	told       time.Time
	lostTold   int64
	lostAt     time.Time
	wasOn      bool
}

func newStream(st Station, password string, mix *Mixer, first time.Duration) *Stream {
	s := &Stream{station: st, password: password, mix: mix, state: "connecting", done: make(chan struct{}),
		first: first}
	s.ctx, s.stop = context.WithCancel(context.Background())
	return s
}

func (s *Stream) run() {
	defer close(s.done)
	delay, ever := time.Duration(0), false
	for {
		began := time.Now()
		ran, err := s.once()
		if s.ctx.Err() != nil {
			return
		}
		ever = ever || ran
		// A password that worked before is right: then the server has some
		// other trouble, and it is tried again.
		if errors.Is(err, errLogin) && !ever {
			s.report("refused", errLogin.Error())
			return
		}
		s.report("retrying", streamReason(err))
		if ran && time.Since(began) > steadyAfter {
			delay = 0
		}
		delay = min(max(2*delay, s.first), retryMost)
		select {
		case <-s.ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func (s *Stream) login() string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(s.station.User+":"+s.password))
}

// connect asks the server to take the show.
func (s *Stream) connect() (net.Conn, error) {
	st := &s.station
	d := net.Dialer{Timeout: stationWait}
	conn, err := d.DialContext(s.ctx, "tcp", st.address())
	if err != nil {
		return nil, err
	}
	undo := context.AfterFunc(s.ctx, func() { conn.Close() })
	defer undo()
	conn.SetDeadline(time.Now().Add(stationWait))
	if st.HTTPS {
		conn = tls.Client(conn, &tls.Config{ServerName: st.Host})
	}
	path := (&url.URL{Path: st.Mount}).EscapedPath()
	_, err = fmt.Fprintf(conn, "PUT %s HTTP/1.1\r\nHost: %s\r\nAuthorization: %s\r\n"+
		"User-Agent: Sona Broadcast Center\r\nContent-Type: %s\r\nIce-Name: %s\r\nIce-Description: %s\r\n"+
		"Ice-Bitrate: %d\r\nIce-Public: 0\r\nExpect: 100-continue\r\n\r\n",
		path, st.address(), s.login(), formats[st.Format].kind, st.Name, st.Description, st.Bitrate)
	var answer []byte
	buf := make([]byte, 2048)
	for err == nil && !bytes.Contains(answer, []byte("\r\n\r\n")) && len(answer) < 16384 {
		var n int
		n, err = conn.Read(buf)
		answer = append(answer, buf[:n]...)
	}
	if err != nil && len(answer) == 0 {
		conn.Close()
		return nil, err
	}
	line, _, _ := strings.Cut(string(answer), "\r\n")
	version, rest, _ := strings.Cut(line, " ")
	code, _ := strconv.Atoi(strings.SplitN(rest, " ", 2)[0])
	if !strings.HasPrefix(version, "HTTP/") {
		code = 0
	}
	if code == 100 || code/100 == 2 {
		conn.SetDeadline(time.Time{})
		return conn, nil
	}
	if code == 403 { // Icecast says in the page why it refuses.
		conn.SetDeadline(time.Now().Add(time.Second))
		more, _ := io.ReadAll(io.LimitReader(conn, 4096))
		answer = append(answer, more...)
	}
	conn.Close()
	switch {
	case code == 0:
		return nil, errNotIcecast
	case code == 409, code == 403 && bytes.Contains(bytes.ToLower(answer), []byte("in use")):
		return nil, errBusy
	case code == 401, code == 403:
		return nil, errLogin
	case code == 404:
		return nil, errNoMount
	}
	return nil, errors.New("The station answered " + rest)
}

// once sends the show until the connection ends. ran says whether sound went
// to the server.
func (s *Stream) once() (ran bool, err error) {
	conn, err := s.connect()
	if err != nil {
		return false, err
	}
	defer conn.Close()
	f := formats[s.station.Format]
	args := append([]string{"-nostdin", "-v", "error", "-f", "f32le", "-ar", strconv.Itoa(Rate),
		"-ac", strconv.Itoa(Channels), "-i", "pipe:0"}, f.args...)
	args = append(args, "-b:a", strconv.Itoa(s.station.Bitrate)+"k", "-flush_packets", "1", "pipe:1")
	cmd := exec.Command("ffmpeg", args...)
	cmd.SysProcAttr = withParent()
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return false, errEncoder
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return false, errEncoder
	}
	if cmd.Start() != nil {
		return false, errEncoder
	}
	defer cmd.Wait()
	defer cmd.Process.Kill()

	k := s.mix.addSink()
	defer s.mix.dropSink(k)
	over := make(chan struct{})
	defer close(over)
	go func() {
		defer in.Close() // Then ffmpeg gives what it still has, and ends.
		for {
			select {
			case b := <-k.blocks:
				if _, err := in.Write(b); err != nil {
					return
				}
				s.lost.Add(k.lost.Swap(0))
			case <-s.ctx.Done():
				return
			case <-over:
				return
			}
		}
	}()
	// Leaving the air may take two seconds, and no more.
	undo := context.AfterFunc(s.ctx, func() {
		select {
		case <-over:
		case <-time.After(2 * time.Second):
			cmd.Process.Kill()
			conn.Close()
		}
	})
	defer undo()
	// The server says nothing more while all is well. When it hangs up, this
	// notices before the next sound is sent.
	go func() {
		io.Copy(io.Discard, conn)
		conn.Close()
	}()
	buf := make([]byte, 16384)
	for {
		n, err := out.Read(buf)
		if n > 0 {
			conn.SetWriteDeadline(time.Now().Add(stationWait))
			if _, err := conn.Write(buf[:n]); err != nil {
				return ran, err
			}
			if !ran {
				ran = true
				s.report("on", "")
			}
		}
		if err != nil {
			return ran, errEncoder
		}
	}
}

// sendTitle tells the server what plays. Plain Icecast reads song; Liquidsoap,
// which AzuraCast uses, prefers artist and title. now says whether it is still
// the newest one. A failure never touches the sound.
func (s *Stream) sendTitle(t Track, now func() bool) {
	song := t.Title
	if t.Artist != "" {
		song = t.Artist + " - " + t.Title
	}
	q := url.Values{"mount": {s.station.Mount}, "mode": {"updinfo"}, "charset": {"UTF-8"}, "song": {song},
		"title": {t.Title}}
	if t.Artist != "" {
		q.Set("artist", t.Artist)
	}
	scheme := "http"
	if s.station.HTTPS {
		scheme = "https"
	}
	web := http.Client{Timeout: 5 * time.Second}
	for try := range 4 {
		if try > 0 {
			select {
			case <-s.ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
		}
		if !now() {
			return
		}
		r, err := http.NewRequestWithContext(s.ctx, "GET", scheme+"://"+s.station.address()+"/admin/metadata?"+q.Encode(), nil)
		if err != nil {
			return
		}
		r.Header.Set("Authorization", s.login())
		r.Header.Set("User-Agent", "Sona Broadcast Center")
		a, err := web.Do(r)
		if err != nil {
			continue
		}
		a.Body.Close()
		if a.StatusCode/100 == 2 {
			return
		}
		fmt.Fprintln(os.Stderr, "a song title was not taken:", a.Status)
		if a.StatusCode == 401 || a.StatusCode == 403 {
			return
		}
	}
}

// ----- the show's side of it -----

type secret struct {
	Password string `json:"password"`
}

// goOnAir begins to send the show to the station.
func (s *Show) goOnAir() error {
	switch {
	case s.stream != nil:
		return nil
	case s.set.Station.Host == "":
		return errNoStation
	case s.password == "":
		return errNoPassword
	}
	x := newStream(s.set.Station, s.password, s.mix, s.retryFirst)
	x.report = func(state, why string) {
		select {
		case s.post <- func() { s.streamSaid(x, state, why) }:
		case <-x.ctx.Done():
		}
	}
	s.stream, s.newStream = x, true
	go x.run()
	return nil
}

func (s *Show) leaveAir() bool {
	if s.stream == nil {
		return false
	}
	s.stream.stop()
	s.stream, s.newStream = nil, true
	return true
}

// streamSaid deals with what a stream reports, unless it is an old one.
func (s *Show) streamSaid(x *Stream, state, why string) {
	if s.stream != x {
		return
	}
	was := x.state
	x.state, x.why, s.newStream = state, why, true
	name := s.stationName()
	switch state {
	case "on":
		what := "stream-on"
		if x.wasOn {
			what = "stream-back"
		}
		x.wasOn = true
		s.mix.Add(NewTones(90, 880, 1175, 1760)) // three up: on the air
		s.tell(Note{What: what, Station: name})
		s.titleNow()
	case "retrying":
		if was != "retrying" {
			x.told = s.now()
			what := "stream-failed"
			if x.wasOn {
				what = "stream-lost"
			}
			s.tell(Note{What: what, Why: why, Station: name, Urgent: true})
		}
	case "refused":
		s.stream = nil
		s.tell(Note{What: "stream-refused", Why: why, Station: name, Urgent: true})
	}
}

func (s *Show) stationName() string {
	if s.set.Station.Name != "" {
		return s.set.Station.Name
	}
	return s.set.Station.Host
}

// titleNow sends the title of the song that plays.
func (s *Show) titleNow() {
	n := s.titles.Add(1)
	x := s.stream
	if x == nil || x.state != "on" || s.cur == nil || !formats[x.station.Format].titles {
		return
	}
	t := s.cur.line.Track
	s.aside(func() { x.sendTitle(t, func() bool { return s.titles.Load() == n }) })
}

// watchStream reminds of a station that stays away, and of sound that is lost
// because the network is too slow.
func (s *Show) watchStream(now time.Time) {
	x := s.stream
	if x == nil {
		return
	}
	if x.state == "retrying" && now.Sub(x.told) >= time.Minute {
		x.told = now
		s.tell(Note{What: "stream-still", Why: x.why, Station: s.stationName(), Urgent: true})
	}
	if lost := x.lost.Load(); lost > x.lostTold && now.Sub(x.lostAt) >= time.Minute {
		x.lostTold, x.lostAt = lost, now
		s.tell(Note{What: "stream-losing", Urgent: true})
	}
}

// changeStation takes new settings for the station. A password that is not
// given stays as it was.
func (s *Show) changeStation(r *request) reply {
	st := s.set.Station
	if err := json.Unmarshal(r.Settings, &st); err != nil {
		return reply{"ok": false, "why": "not-understood", "detail": err.Error()}
	}
	st.tidy()
	if r.Password != nil && *r.Password != s.password {
		if err := writeJSON(s.passwordFile, secret{*r.Password}); err != nil {
			return outcome(err)
		}
		s.password = *r.Password
	}
	s.set.Station, s.newSet, s.newStream = st, true, true
	s.saveSettings()
	if s.leaveAir() {
		return outcome(s.goOnAir())
	}
	return reply{"ok": true}
}

func (s *Show) streamNow() reply {
	a := reply{"state": "off", "password": s.password != "", "station": s.stationName()}
	if s.stream != nil {
		a["state"] = s.stream.state
		if s.stream.why != "" {
			a["why"] = s.stream.why
		}
	}
	return a
}
