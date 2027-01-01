package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Voice is one sound that plays: a song, a jingle, a tone.
type Voice struct {
	Bus    Bus
	Offset float64 // where in the file it began, in seconds

	blocks    chan []float32
	quit      chan struct{}
	closeOnce sync.Once
	cmd       *exec.Cmd
	played    atomic.Int64 // frames

	// The rest belongs to the mixer, and is guarded by its lock.
	cur                []float32
	gain, target, step float32
	stopAtZero         bool
	started            bool
	next               *Voice // starts when this one has played nextAt frames
	nextAt             int64
	nextFade           float64
}

func newVoice(bus Bus, offset float64) *Voice {
	return &Voice{Bus: bus, Offset: offset, gain: 1, target: 1,
		blocks: make(chan []float32, 64), quit: make(chan struct{})}
}

// withParent makes a program we start end when we end, however that happens.
func withParent() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
}

// decoder is the ffmpeg that reads a file from some second on. "file:" keeps
// ffmpeg from taking a name with a colon in it for an address. It gives the
// "au" format, whose header says how many sides there are: asked to make two of
// one, ffmpeg would make a mono file quieter.
func decoder(path string, offset float64) *exec.Cmd {
	args := []string{"-nostdin", "-v", "error"}
	if offset > 0 {
		args = append(args, "-ss", strconv.FormatFloat(offset, 'f', 3, 64))
	}
	args = append(args, "-i", "file:"+path, "-map", "0:a:0",
		"-af", "aformat=channel_layouts=mono|stereo", "-ar", strconv.Itoa(Rate),
		"-c:a", "pcm_f32be", "-f", "au", "pipe:1")
	cmd := exec.Command("ffmpeg", args...)
	cmd.SysProcAttr = withParent()
	return cmd
}

// decoded reads what the decoder gives.
type decoded struct {
	in    io.Reader
	sides int
	buf   []byte
}

func newDecoded(r io.Reader) (*decoded, error) {
	in := bufio.NewReaderSize(r, BlockBytes)
	head := make([]byte, 24)
	if _, err := io.ReadFull(in, head); err != nil {
		return nil, err
	}
	start, sides := binary.BigEndian.Uint32(head[4:]), binary.BigEndian.Uint32(head[20:])
	if string(head[:4]) != ".snd" || start < 24 || sides < 1 || sides > 2 {
		return nil, errNoSound
	}
	_, err := in.Discard(int(start) - 24)
	return &decoded{in, int(sides), make([]byte, BlockFrames*4*int(sides))}, err
}

// next gives the next block, or what is left with the error that ended it.
func (d *decoded) next() ([]float32, error) {
	n, err := io.ReadFull(d.in, d.buf)
	frames := n / 4 / d.sides
	s := make([]float32, frames*Channels)
	for i := range s {
		s[i] = math.Float32frombits(binary.BigEndian.Uint32(d.buf[i*d.sides/Channels*4:]))
	}
	return s, err
}

// NewFileVoice starts to read a file. It makes no sound until it is added to
// the mixer.
func NewFileVoice(path string, offset float64, bus Bus) (*Voice, error) {
	cmd := decoder(path, offset)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	v := newVoice(bus, offset)
	v.cmd = cmd
	go func() {
		v.read(out)
		cmd.Wait()
	}()
	return v, nil
}

// NewMemoryVoice plays sound that is already there, so it starts at once.
func NewMemoryVoice(sound []float32, bus Bus) *Voice {
	v := newVoice(bus, 0)
	go func() {
		defer close(v.blocks)
		for len(sound) > 0 {
			n := min(len(sound), BlockSamples)
			select {
			case v.blocks <- sound[:n]:
			case <-v.quit:
				return
			}
			sound = sound[n:]
		}
	}()
	return v
}

// NewTones makes short beeps for the person, one after the other.
func NewTones(ms int, tones ...float64) *Voice {
	frames, edge := Rate*ms/1000, Rate/200
	var s []float32
	for _, freq := range tones {
		for i := range frames {
			g := 0.25 * min(1, float64(i)/float64(edge), float64(frames-i)/float64(edge))
			x := float32(g * math.Sin(2*math.Pi*freq*float64(i)/Rate))
			s = append(s, x, x)
		}
	}
	return NewMemoryVoice(s, BusCue)
}

func fromBytes(b []byte) []float32 {
	s := make([]float32, len(b)/4)
	for i := range s {
		s[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return s
}

func (v *Voice) read(r io.Reader) {
	defer close(v.blocks)
	d, err := newDecoded(r)
	for err == nil {
		var s []float32
		if s, err = d.next(); len(s) > 0 {
			select {
			case v.blocks <- s:
			case <-v.quit:
				return
			}
		}
	}
}

// readAll decodes a file from some second to its end.
func readAll(path string, from float64) ([]float32, error) {
	cmd := decoder(path, from)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var all []float32
	d, err := newDecoded(out)
	for err == nil {
		var s []float32
		s, err = d.next()
		all = append(all, s...)
	}
	return all, cmd.Wait()
}

// pull fills dst with what comes next. done says that there is no more.
func (v *Voice) pull(dst []float32, patient bool) (n int, done bool) {
	for n < len(dst) {
		if len(v.cur) == 0 {
			var ok bool
			if patient {
				v.cur, ok = <-v.blocks
			} else {
				select {
				case v.cur, ok = <-v.blocks:
				default:
					return n, false
				}
			}
			if !ok {
				return n, true
			}
		}
		c := copy(dst[n:], v.cur)
		v.cur = v.cur[c:]
		n += c
	}
	return n, false
}

// Position is the place in the file, in seconds.
func (v *Voice) Position() float64 {
	return v.Offset + float64(v.played.Load())/Rate
}

// Close stops the reading. It may be called more than once.
func (v *Voice) Close() {
	v.closeOnce.Do(func() {
		close(v.quit)
		if v.cmd != nil && v.cmd.Process != nil {
			v.cmd.Process.Kill()
		}
	})
}

func (v *Voice) fade(secs float64) {
	v.target, v.stopAtZero = 0, true
	if secs <= 0 {
		v.gain = 0
		return
	}
	v.step = v.gain / float32(secs*Rate)
}

// player is a running pacat that plays what is written to it.
type player struct {
	cmd *exec.Cmd
	w   *os.File
}

func (p *player) close() {
	p.w.Close()
	p.cmd.Process.Kill()
}

// output is one of the mixer's three ways out.
type output struct {
	name    string
	lead    chan []byte // for the one that sets the pace: one block at a time
	follow  chan []byte // for the others: a few, as their clock is another one
	pipe    atomic.Pointer[player]
	stalled bool // only the sound loop touches it
}

func newOutput(name string) *output {
	return &output{name: name, lead: make(chan []byte), follow: make(chan []byte, 8)}
}

func (o *output) Open() bool { return o.pipe.Load() != nil }

// pacat starts PulseAudio's little player or recorder, which PipeWire answers.
func pacat(mode, device, name string, latency time.Duration, more ...string) *exec.Cmd {
	args := []string{mode, "--raw", "--format=float32le",
		"--rate=" + strconv.Itoa(Rate), "--channels=" + strconv.Itoa(Channels),
		"--latency-msec=" + strconv.Itoa(int(latency.Milliseconds())),
		"--client-name=Sona Broadcast Center " + name, "--stream-name=" + name}
	if device != "" {
		args = append(args, "--device="+device)
	}
	cmd := exec.Command("pacat", append(args, more...)...)
	cmd.SysProcAttr = withParent()
	return cmd
}

// onlyThere makes pacat end when its device is missing or goes away, where
// PipeWire would move it to another one.
func onlyThere(device string) []string {
	if device == "" {
		return nil
	}
	return []string{"--property=node.dont-fallback=true", "--property=node.dont-reconnect=true"}
}

// Start opens the output on a device; "" is the computer's own choice.
func (o *output) Start(device string) error {
	var more []string
	if o.name == "program" {
		// PipeWire remembers how loud each program was. What goes to the
		// listeners must always leave at its full level. And without its own
		// device it must end: PipeWire would play it from the speakers.
		more = append(onlyThere(device), "--volume=65536", "--property=state.restore-props=false")
	}
	cmd := pacat("--playback", device, o.name, 60*time.Millisecond, more...)
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd.Stdin = r
	err = cmd.Start()
	r.Close()
	if err != nil {
		w.Close()
		return err
	}
	// The smallest pipe there is, so that a key is heard quickly: a tenth of a
	// second later, with the 60 milliseconds above. That much is needed on a
	// busy computer (tests/sound_test.py measures both).
	const fSetPipeSize = 1031
	syscall.Syscall(syscall.SYS_FCNTL, w.Fd(), fSetPipeSize, BlockBytes)
	go cmd.Wait()
	o.Shut()
	o.pipe.Store(&player{cmd, w})
	return nil
}

// Shut closes the output.
func (o *output) Shut() {
	if p := o.pipe.Swap(nil); p != nil {
		p.close()
	}
}

// offer gives a block to an output that follows. When it takes no more, its
// clock is slower than that of the one that leads: the block is left out.
func (o *output) offer(b []byte) {
	select {
	case o.follow <- b:
	default:
	}
}

// stallAfter is how long the output that sets the pace may take no sound
// before the show goes on without waiting for it.
const stallAfter = 500 * time.Millisecond

// push gives a block to the output that sets the pace, and waits until it is
// taken. A sound card that hangs (Bluetooth, USB) must not stop the show: then
// this reports false, until the card takes sound again.
func (o *output) push(b []byte, m *Mixer) bool {
	if o.stalled {
		select {
		case o.lead <- b:
			o.stalled = false
			return true
		default:
			return false
		}
	}
	t := time.NewTimer(stallAfter)
	defer t.Stop()
	select {
	case o.lead <- b:
		return true
	case <-m.stop:
		return false
	case <-t.C:
		o.stalled = true
		return false
	}
}

// run writes the blocks to the device.
func (o *output) run(m *Mixer) {
	for {
		var b []byte
		select {
		case <-m.stop:
			return
		case b = <-o.lead:
		case b = <-o.follow:
		}
		p := o.pipe.Load()
		if p == nil {
			continue
		}
		if _, err := p.w.Write(b); err != nil {
			if o.pipe.CompareAndSwap(p, nil) {
				m.failed(o.name)
			}
			p.close()
		}
	}
}

// micInput is the microphone while it is open, or Sona Media Center while it
// is on the air.
type micInput struct {
	cmd              *exec.Cmd
	blocks           chan []float32
	cushion, backlog int // how many blocks it waits for, and how many it keeps
	primed           bool
	dead             atomic.Bool   // its recorder has ended
	gave             bool          // sound has come from it; this and the next belong to the mixer
	dry              time.Duration // for how long none came
}

// over says that nothing comes from it any more.
func (mic *micInput) over() bool { return mic.dead.Load() || mic.dry > 1500*time.Millisecond }

var (
	errNoMic    = errors.New("no-microphone")
	errOwnSound = errors.New("own-sound") // the computer's own choice is one of its outputs
	errNoMedia  = errors.New("no-media-center")
)

// usualMic is the microphone the computer uses when nobody chose one. It has
// to be asked for by its name: when a microphone goes away, PipeWire gives the
// sound of the speakers to a recorder that has not named one, and the listeners
// would hear the screen reader.
func usualMic() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "pactl", "get-default-source").Output()
	name := strings.TrimSpace(string(out))
	switch {
	case err != nil || name == "" || strings.HasPrefix(name, "@"):
		return "", errNoMic
	case strings.HasSuffix(name, ".monitor"):
		return "", errOwnSound
	}
	return name, nil
}

// Sound comes from a microphone in uneven pieces of about three blocks. So
// many blocks have to be there before it is heard, and with more than the
// other number the oldest are thrown away, so that the voice stays close to
// the lips.
const (
	micCushion = 4
	micBacklog = 8

	// Nobody hears how late music is, but everybody hears a gap in it.
	mediaCushion = 8
	mediaBacklog = 24
)

// mediaSink is the output that all sound of Sona Media Center goes through. It
// is there while that program is open. Its volume comes after it, so that
// listeners do not hear it when the person turns Sona Media Center down.
const mediaSink = "sona-media-center"

// openMedia takes the sound of Sona Media Center, and of nothing else.
func openMedia() (*micInput, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "pactl", "list", "short", "sources").Output()
	if err != nil {
		return nil, fmt.Errorf("the sound system does not answer: %w", err)
	}
	const source = mediaSink + ".monitor"
	if !strings.Contains(string(out), "\t"+source+"\t") {
		return nil, errNoMedia
	}
	return record(source, "media center", 60*time.Millisecond, mediaCushion, mediaBacklog)
}

func newInput(cushion, backlog int) *micInput {
	return &micInput{cushion: cushion, backlog: backlog, blocks: make(chan []float32, 2*backlog)}
}

func openMic(device string) (*micInput, error) {
	if device == "" {
		var err error
		if device, err = usualMic(); err != nil {
			return nil, err
		}
	}
	return record(device, "microphone", 30*time.Millisecond, micCushion, micBacklog)
}

// record takes the sound of one device until it is closed, or the device goes.
func record(device, name string, latency time.Duration, cushion, backlog int) (*micInput, error) {
	cmd := pacat("--record", device, name, latency, onlyThere(device)...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("the %s could not be opened: %w", name, err)
	}
	mic := newInput(cushion, backlog)
	mic.cmd = cmd
	go func() {
		buf := make([]byte, BlockBytes)
		for {
			if _, err := io.ReadFull(out, buf); err != nil {
				mic.dead.Store(true)
				cmd.Wait()
				return
			}
			select {
			case mic.blocks <- fromBytes(buf):
			default:
			}
		}
	}()
	return mic, nil
}

// take gives the next block, or nil.
func (mic *micInput) take() []float32 {
	if !mic.primed && len(mic.blocks) < mic.cushion {
		return nil
	}
	mic.primed = true
	for {
		select {
		case b := <-mic.blocks:
			if len(mic.blocks) <= mic.backlog {
				return b
			}
		default:
			mic.primed = false
			return nil
		}
	}
}

func (mic *micInput) Close() {
	if mic.cmd != nil {
		mic.cmd.Process.Kill()
	}
}
