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
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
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

// Station is a place the show is sent to. The password is kept apart from it.
type Station struct {
	ID          int64  `json:"id"`
	Use         bool   `json:"use"`   // it gets the show when the person goes on air
	Label       string `json:"label"` // what the person calls it, here only
	Name        string `json:"name"`  // shown to listeners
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
	for _, f := range []*string{&st.Label, &st.Name, &st.Description, &st.Host, &st.Mount, &st.User} {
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
	errNoneUsed   = errors.New("no-station-used")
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
	streamHolds = 10               // seconds of sound that wait for a slow network
	retryFirst  = 2 * time.Second
	retryMost   = time.Minute
	steadyAfter = 10 * time.Second // a connection that held so long worked
)

// sink is a copy of the program for a stream or a recording. It holds some
// seconds, for a network or a disk that stalls. When it is full, sound is lost
// there, but the show itself never waits.
type sink struct {
	blocks chan []byte
	lost   atomic.Int64
	from   int64 // the frame of the mixer that it begins with
}

func (m *Mixer) addSink(secs int) *sink {
	k := &sink{blocks: make(chan []byte, secs*Rate/BlockFrames)}
	m.mu.Lock()
	k.from = m.made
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
	name       string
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

	k := s.mix.addSink(streamHolds)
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

// secret is the file with the passwords, by the numbers of the stations.
type secret struct {
	Password  string            `json:"password,omitempty"` // of version 0.1.0
	Passwords map[string]string `json:"passwords"`
}

func (st *Station) key() string { return strconv.FormatInt(st.ID, 10) }

// called is what the person knows it by.
func (st *Station) called() string {
	if st.Label != "" {
		return st.Label
	}
	if st.Name != "" {
		return st.Name
	}
	return st.Host
}

func (s *Show) station(id int64) *Station {
	for i := range s.set.Stations {
		if s.set.Stations[i].ID == id {
			return &s.set.Stations[i]
		}
	}
	return nil
}

// takeOldStation brings over the one station that version 0.1.0 knew.
func (s *Show) takeOldStation(password string) {
	old := s.set.OldStation
	s.set.OldStation = nil
	if old == nil || old.Host == "" || len(s.set.Stations) > 0 {
		return
	}
	old.ID, old.Use = 1, true
	s.set.Stations = []Station{*old}
	if password != "" {
		s.passwords[old.key()] = password
	}
	// The password first: when only that is written, all of this is done again.
	if err := s.savePasswords(); err == nil {
		s.set.tidy()
		s.saveSettings()
	}
}

func (s *Show) savePasswords() error {
	return writeJSON(s.passwordFile, secret{Passwords: s.passwords})
}

// goOnAir begins to send the show to every station that is used.
func (s *Show) goOnAir() error {
	if len(s.set.Stations) == 0 {
		return errNoStation
	}
	err := errNoneUsed
	var without []*Station
	for i := range s.set.Stations {
		st := &s.set.Stations[i]
		switch {
		case !st.Use:
		case s.passwords[st.key()] == "":
			without = append(without, st)
		default:
			s.connect(st)
			err = nil
		}
	}
	if err == nil && s.set.RecordOnAir && s.recorder == nil {
		if e := s.record(true); e != nil {
			s.tell(Note{What: "record-failed", Why: reason(e), Urgent: true})
		}
	}
	if err != nil && len(without) > 0 {
		return errNoPassword
	}
	for _, st := range without {
		s.tell(Note{What: "stream-refused", Why: errNoPassword.Error(), Station: st.called(), Still: true, Urgent: true})
	}
	return err
}

// allUsed stands for every station that is used, in Settings.ScheduleStation.
const allUsed = -1

// connectSchedule connects the schedule to the station that the person chose for
// it, when it begins while nobody may be there. What is on the air already stays
// so. It is not recorded as a broadcast of theirs: it can go on for months.
// a is told which stations are connected now, and which had the show before.
func (s *Show) connectSchedule(a reply) {
	var now, before []string
	id := s.set.ScheduleStation
	if id == 0 || !s.scheduled() {
		return
	}
	for i := range s.set.Stations {
		st := &s.set.Stations[i]
		switch {
		case s.streams[st.ID] != nil:
			before = append(before, st.called())
		case id != st.ID && (id != allUsed || !st.Use):
		case s.passwords[st.key()] == "":
			s.tell(Note{What: "stream-refused", Why: errNoPassword.Error(), Station: st.called(), Still: len(s.streams) > 0, Urgent: true})
		default:
			s.connect(st)
			now = append(now, st.called())
		}
	}
	a["connecting"], a["connected"] = now, before
}

func (s *Show) connect(st *Station) {
	if s.streams[st.ID] != nil {
		return
	}
	x := newStream(*st, s.passwords[st.key()], s.mix, s.retryFirst)
	x.name = st.called()
	x.report = func(state, why string) {
		select {
		case s.post <- func() { s.streamSaid(x, state, why) }:
		case <-x.ctx.Done():
		}
	}
	s.streams[st.ID], s.newStream = x, true
	go x.run()
}

func (s *Show) disconnect(id int64) bool {
	x := s.streams[id]
	if x == nil {
		return false
	}
	x.stop()
	delete(s.streams, id)
	s.newStream = true
	return true
}

func (s *Show) leaveAir() {
	for id := range s.streams {
		s.disconnect(id)
	}
}

// heardElsewhere says whether a station other than this one has the show.
func (s *Show) heardElsewhere(not *Stream) bool {
	for _, x := range s.streams {
		if x != not && x.state == "on" {
			return true
		}
	}
	return false
}

// streamSaid deals with what a stream reports, unless it is an old one.
func (s *Show) streamSaid(x *Stream, state, why string) {
	id := x.station.ID
	if s.streams[id] != x {
		return
	}
	was := x.state
	x.state, x.why, s.newStream = state, why, true
	still := s.heardElsewhere(x)
	switch state {
	case "on":
		what := "stream-on"
		if x.wasOn {
			what = "stream-back"
		}
		x.wasOn = true
		s.mix.Add(NewTones(90, 880, 1175, 1760)) // three up: on the air
		s.tell(Note{What: what, Station: x.name, Still: still})
		s.titleNow()
	case "retrying":
		if was != "retrying" {
			x.told = s.now()
			what := "stream-failed"
			if x.wasOn {
				what = "stream-lost"
			}
			s.tell(Note{What: what, Why: why, Station: x.name, Still: still, Urgent: true})
		}
	case "refused":
		delete(s.streams, id)
		s.tell(Note{What: "stream-refused", Why: why, Station: x.name, Still: still, Urgent: true})
	}
}

// titleNow sends the title of the song that plays.
func (s *Show) titleNow() {
	n := s.titles.Add(1)
	if s.cur == nil {
		return
	}
	t := s.cur.line.Track
	if m := s.cur.parts.mark(); m != nil {
		t.Title, t.Artist = m.Title, m.Artist
	}
	for _, x := range s.streams {
		if x.state == "on" && formats[x.station.Format].titles {
			s.aside(func() { x.sendTitle(t, func() bool { return s.titles.Load() == n }) })
		}
	}
}

// watchStream reminds of a station that stays away, and of sound that is lost
// because the network is too slow.
func (s *Show) watchStream(now time.Time) {
	for _, x := range s.streams {
		if x.state == "retrying" && now.Sub(x.told) >= time.Minute {
			x.told = now
			s.tell(Note{What: "stream-still", Why: x.why, Station: x.name, Still: s.heardElsewhere(x), Urgent: true})
		}
		if lost := x.lost.Load(); lost > x.lostTold && now.Sub(x.lostAt) >= time.Minute {
			x.lostTold, x.lostAt = lost, now
			s.tell(Note{What: "stream-losing", Station: x.name, Urgent: true})
		}
	}
}

// changeStation takes new settings for a station, or a new station. A password
// that is not given stays as it was. While the show is on the air, a station
// that is used is connected with them at once.
func (s *Show) changeStation(r *request) reply {
	st := Station{Use: true}
	old := s.station(r.Station)
	if old != nil {
		st = *old
	} else if r.Station != 0 {
		return refused("gone-station")
	}
	if err := json.Unmarshal(r.Settings, &st); err != nil {
		return reply{"ok": false, "why": "not-understood", "detail": err.Error()}
	}
	st.ID = r.Station
	if old == nil {
		st.ID = 1
		for _, o := range s.set.Stations {
			st.ID = max(st.ID, o.ID+1)
		}
	}
	st.tidy()
	only := old != nil // another label: its listeners hear nothing of that
	if only {
		was := *old
		was.Label = st.Label
		only = was == st
	}
	if r.Password != nil && *r.Password != s.passwords[st.key()] {
		only = false
		was := s.passwords
		s.passwords = maps.Clone(was)
		s.passwords[st.key()] = *r.Password
		if err := s.savePasswords(); err != nil {
			s.passwords = was
			return outcome(err)
		}
	}
	if old != nil {
		*old = st
	} else {
		s.set.Stations = append(s.set.Stations, st)
	}
	if x := s.streams[st.ID]; only && x != nil {
		x.name = st.called()
		s.stationsChanged()
		return reply{"ok": true, "station": st.ID, "connecting": false}
	}
	onAir := len(s.streams) > 0
	// The schedule can be at a station that is not used otherwise.
	connecting := (s.disconnect(st.ID) || onAir && st.Use) && s.passwords[st.key()] != ""
	if connecting {
		s.connect(&st)
	}
	s.stationsChanged()
	return reply{"ok": true, "station": st.ID, "connecting": connecting}
}

func (s *Show) stationsChanged() {
	s.newSet, s.newStream = true, true
	s.saveSettings()
}

// useStation says whether a station gets the show. On the air, that counts at
// once.
func (s *Show) useStation(st *Station, r *request) reply {
	if r.On && len(s.streams) > 0 {
		if s.passwords[st.key()] == "" {
			return outcome(errNoPassword)
		}
		s.connect(st)
	}
	if !r.On {
		s.disconnect(st.ID)
	}
	st.Use = r.On
	s.stationsChanged()
	return reply{"ok": true, "connecting": s.streams[st.ID] != nil}
}

func (s *Show) removeStation(st *Station, _ *request) reply {
	id, key := st.ID, st.key()
	s.disconnect(id)
	s.set.Stations = slices.DeleteFunc(s.set.Stations, func(o Station) bool { return o.ID == id })
	if s.set.ScheduleStation == id {
		s.set.ScheduleStation = 0 // A new station can get this number.
	}
	s.stationsChanged()
	if _, there := s.passwords[key]; there {
		delete(s.passwords, key)
		return outcome(s.savePasswords())
	}
	return reply{"ok": true}
}

// streamNow is how things stand with the stations: "on" when at least one has
// the show, else "connecting" or "retrying", and "off" when none is wanted.
func (s *Show) streamNow() reply {
	state, some := "off", []reply{}
	for i := range s.set.Stations {
		st := &s.set.Stations[i]
		x := s.streams[st.ID]
		if x == nil {
			continue
		}
		one := reply{"id": st.ID, "station": x.name, "state": x.state}
		if x.why != "" {
			one["why"] = x.why
		}
		some = append(some, one)
		if state == "off" || x.state == "on" || x.state == "connecting" && state == "retrying" {
			state = x.state
		}
	}
	return reply{"state": state, "stations": some}
}
