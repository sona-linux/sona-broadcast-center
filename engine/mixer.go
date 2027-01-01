package main

import (
	"encoding/binary"
	"math"
	"sync"
	"time"
)

// All sound inside the engine is 48 kHz stereo, made in small blocks.
const (
	Rate         = 48000
	Channels     = 2
	BlockFrames  = 512
	BlockSamples = BlockFrames * Channels
	BlockBytes   = BlockSamples * 4
	BlockTime    = time.Second * BlockFrames / Rate
)

// Bus says who hears a voice. Air goes to the listeners, Cue only to the
// person who runs the show.
type Bus int

const (
	BusAir Bus = iota
	BusCue
)

type EventKind int

const (
	EvStarted EventKind = iota
	EvEnded
)

type Event struct {
	Kind  EventKind
	Voice *Voice
}

// Mixer adds up the voices and the microphone, and makes three mixes:
//
//	program  for the listeners: music, jingles, the microphone and Sona Media Center
//	monitor  what the person hears of it, without their own voice, and without
//	         Sona Media Center, which they already hear from itself
//	cue      only for the person: listening ahead, warning tones
type Mixer struct {
	mu     sync.Mutex
	voices []*Voice
	events []Event
	news   chan struct{} // there are events, or something to tell
	tell   []string      // names of outputs that failed or came back
	mic    *micInput
	media  *micInput // Sona Media Center, while it is on the air
	sinks  []*sink   // copies of the program, for the station

	Monitor, Cue, Program *output

	micGain, micTarget float32
	airGain, dimGain   float32
	under              float32 // how loud the music stays under the voice
	hearMic            bool
	dim                bool // the person listens ahead on the same output
	micPeak            float32

	mediaGain, mediaTarget, mediaStep float32
	mediaPeak                         float32 // since it was last asked for

	air, cue, tmp, monitor, program []float32
	queue                           []slot

	// patient makes the mixer wait for a file that is read too slowly, where
	// it would play on without it. For tests, which mix faster than it plays.
	patient   bool
	openMic   func(device string) (*micInput, error)
	openMedia func() (*micInput, error)

	stop, stopped chan struct{}
}

// slot is a voice in the block that is being made, and the frame it starts at.
type slot struct {
	v    *Voice
	from int
}

func NewMixer() *Mixer {
	block := func() []float32 { return make([]float32, BlockSamples) }
	return &Mixer{
		news:    make(chan struct{}, 1),
		Monitor: newOutput("monitor"), Cue: newOutput("cue"), Program: newOutput("program"),
		airGain: 1, dimGain: 1, under: 0.25,
		air: block(), cue: block(), tmp: block(), monitor: block(), program: block(),
		openMic: openMic, openMedia: openMedia,
		stop: make(chan struct{}), stopped: make(chan struct{}),
	}
}

func (m *Mixer) emit(kind EventKind, v *Voice) {
	m.events = append(m.events, Event{kind, v})
	m.wake()
}

func (m *Mixer) wake() {
	select {
	case m.news <- struct{}{}:
	default:
	}
}

// Take gives what happened since it was asked last.
func (m *Mixer) Take() (events []Event, outputs []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	events, outputs = m.events, m.tell
	m.events, m.tell = nil, nil
	return events, outputs
}

func approach(cur, target, step float32) float32 {
	if cur < target {
		return min(cur+step, target)
	}
	return max(cur-step, target)
}

// softClip keeps the sum of several sounds below full scale without the hard
// edge that is heard as crackling.
func softClip(x float32) float32 {
	const t = 0.85
	if x > t {
		d := (x - t) / (1 - t)
		return t + (1-t)*d/(1+d)
	}
	if x < -t {
		d := (-x - t) / (1 - t)
		return -(t + (1-t)*d/(1+d))
	}
	return x
}

// add mixes frames of a voice into a bus, going on with its fade.
func (v *Voice) add(bus, sound []float32) {
	for i := 0; i+1 < len(sound); i += Channels {
		bus[i] += sound[i] * v.gain
		bus[i+1] += sound[i+1] * v.gain
		if v.gain != v.target {
			v.gain = approach(v.gain, v.target, v.step)
		}
	}
}

// render makes one block of every mix.
func (m *Mixer) render() {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.air)
	clear(m.cue)
	m.queue = m.queue[:0]
	for _, v := range m.voices {
		m.queue = append(m.queue, slot{v, 0})
	}
	kept := m.voices[:0]
	for i := 0; i < len(m.queue); i++ {
		v, from := m.queue[i].v, m.queue[i].from
		if !v.started {
			v.started = true
			m.emit(EvStarted, v)
		}
		n, done := v.pull(m.tmp[:BlockSamples-from*Channels], m.patient)
		frames := n / Channels
		sound, bus := m.tmp[:n], m.air[from*Channels:]
		if v.Bus == BusCue {
			bus = m.cue[from*Channels:]
		}
		// The voice waiting for this one starts at its exact frame, also in
		// the middle of a block.
		start := -1
		if v.next != nil {
			if at := v.nextAt - v.played.Load(); at <= int64(frames) {
				start = int(max(at, 0))
			} else if done {
				start = frames
			}
		}
		if start >= 0 {
			next := v.next
			v.next = nil
			v.add(bus, sound[:start*Channels])
			if !done && v.nextFade >= 0 {
				v.fade(v.nextFade)
			}
			v.add(bus[start*Channels:], sound[start*Channels:])
			if from+start < BlockFrames {
				m.queue = append(m.queue, slot{next, from + start})
			} else {
				kept = append(kept, next)
			}
		} else {
			v.add(bus, sound)
		}
		v.played.Add(int64(frames))
		if done || (v.stopAtZero && v.gain == 0) {
			if v.next != nil { // It was stopped while another waited for it.
				v.next.Close()
				v.next = nil
			}
			v.Close()
			m.emit(EvEnded, v)
			continue
		}
		kept = append(kept, v)
	}
	if len(kept) < len(m.voices) {
		clear(m.voices[len(kept):])
	}
	m.voices = kept

	var mic []float32
	if m.mic != nil {
		if mic = m.mic.take(); mic != nil {
			m.mic.gave, m.mic.dry = true, 0
		} else {
			m.mic.dry += BlockTime
		}
	}
	var media []float32
	if m.media != nil {
		media = m.media.take()
		for _, x := range media {
			m.mediaPeak = max(m.mediaPeak, x, -x)
		}
	}
	airTarget, dimTarget := float32(1), float32(1)
	if m.micTarget > 0 {
		airTarget = m.under
	}
	if m.dim {
		dimTarget = 0.3
	}
	const step = 1.0 / (0.15 * Rate) // the whole way in 0.15 seconds
	for i := 0; i < BlockSamples; i += Channels {
		l, r := m.air[i]*m.airGain, m.air[i+1]*m.airGain
		var ml, mr float32
		if mic != nil {
			ml, mr = mic[i]*m.micGain, mic[i+1]*m.micGain
			m.micPeak = max(m.micPeak, ml, -ml, mr, -mr)
		}
		var cl, cr float32
		if media != nil { // It is lowered under the voice, as the music is.
			g := m.mediaGain * m.airGain
			cl, cr = media[i]*g, media[i+1]*g
		}
		m.program[i], m.program[i+1] = softClip(l+ml+cl), softClip(r+mr+cr)
		if !m.hearMic {
			ml, mr = 0, 0
		}
		m.monitor[i], m.monitor[i+1] = softClip((l+ml)*m.dimGain), softClip((r+mr)*m.dimGain)
		m.airGain = approach(m.airGain, airTarget, step)
		m.dimGain = approach(m.dimGain, dimTarget, step)
		m.micGain = approach(m.micGain, m.micTarget, step)
		m.mediaGain = approach(m.mediaGain, m.mediaTarget, m.mediaStep)
	}
	for i := range m.cue {
		m.cue[i] = softClip(m.cue[i])
	}
	if len(m.sinks) > 0 {
		b := toBytes(m.program)
		for _, k := range m.sinks {
			select {
			case k.blocks <- b:
			default:
				k.lost.Add(1)
			}
		}
	}
	if m.mic != nil && m.micGain == 0 && m.micTarget == 0 {
		m.mic.Close()
		m.mic = nil
	}
	if m.media != nil && m.mediaGain == 0 && m.mediaTarget == 0 {
		m.media.Close()
		m.media = nil
	}
}

func toBytes(s []float32) []byte {
	b := make([]byte, len(s)*4)
	for i, x := range s {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(x))
	}
	return b
}

// Run is the sound loop. One output sets the pace: the one for the listeners
// where there is one, else the one the person hears. When none takes sound,
// the clock does, so that the show never stands still.
func (m *Mixer) Run() {
	defer close(m.stopped)
	outs := []*output{m.Program, m.Monitor, m.Cue}
	mixes := [][]float32{m.program, m.monitor, m.cue}
	for _, o := range outs {
		go o.run(m)
	}
	next := time.Now()
	for {
		select {
		case <-m.stop:
			return
		default:
		}
		m.render()
		lead := -1
		for i, o := range outs {
			if !o.Open() {
				continue
			}
			if lead < 0 && o != m.Cue {
				lead = i
				continue
			}
			o.offer(toBytes(mixes[i]))
		}
		if lead >= 0 && outs[lead].push(toBytes(mixes[lead]), m) {
			next = time.Now()
			continue
		}
		next = next.Add(BlockTime)
		if d := time.Until(next); d > 0 {
			time.Sleep(d)
		} else if d < -200*time.Millisecond {
			next = time.Now()
		}
	}
}

// failed is called by an output that lost its device.
func (m *Mixer) failed(name string) {
	m.mu.Lock()
	m.tell = append(m.tell, name)
	m.mu.Unlock()
	m.wake()
}

// Add puts a voice into the mix from the next block on.
func (m *Mixer) Add(v *Voice) {
	m.mu.Lock()
	m.voices = append(m.voices, v)
	m.mu.Unlock()
}

// Arm makes next start when cur has played atFrame frames, or ends before
// that. cur fades out from there within fade seconds; with a negative one it
// plays on. It reports false if cur has already ended.
func (m *Mixer) Arm(cur, next *Voice, atFrame int64, fade float64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, v := range m.voices {
		if v == cur {
			cur.next, cur.nextAt, cur.nextFade = next, atFrame, fade
			return true
		}
	}
	return false
}

// Disarm undoes Arm. It reports false if next has already started.
func (m *Mixer) Disarm(cur, next *Voice) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur.next != next {
		return false
	}
	cur.next = nil
	return true
}

// Fade takes a voice out within some seconds.
func (m *Mixer) Fade(v *Voice, secs float64) {
	m.mu.Lock()
	v.fade(secs)
	m.mu.Unlock()
}

// StopAir takes everything but the microphone off the air within some seconds.
func (m *Mixer) StopAir(secs float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, v := range m.voices {
		if v.Bus == BusAir {
			if v.next != nil {
				v.next.Close()
				v.next = nil
			}
			v.fade(secs)
		}
	}
}

// SetMic opens or closes the microphone. While it is open, the music is
// lowered.
func (m *Mixer) SetMic(open bool, device string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !open {
		m.micTarget = 0
		return nil
	}
	if m.mic != nil && m.mic.over() {
		m.mic.Close()
		m.mic = nil
	}
	if m.mic == nil {
		mic, err := m.openMic(device)
		if err != nil {
			return err
		}
		m.mic = mic
	}
	m.micTarget, m.micPeak = 1, 0
	return nil
}

// DropMic closes the microphone at once and lets the music come back up.
func (m *Mixer) DropMic() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mic != nil {
		m.mic.Close()
		m.mic = nil
	}
	m.micTarget, m.micGain = 0, 0
}

// MicState says whether an open microphone gives sound, whether it has stopped
// (its device is gone), and the loudest it gave since it was opened.
func (m *Mixer) MicState() (gives, over bool, peak float32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mic == nil {
		return false, false, 0
	}
	return m.mic.gave, m.mic.over(), m.micPeak
}

// SetMedia puts what Sona Media Center plays on the air, or takes it off,
// within some seconds.
func (m *Mixer) SetMedia(on bool, secs float64) error {
	m.mu.Lock()
	m.mediaStep = 1
	if secs > 0 {
		m.mediaStep = 1 / float32(secs*Rate)
	}
	if !on {
		m.mediaTarget = 0
		if secs <= 0 {
			m.mediaGain = 0
		}
		m.mu.Unlock()
		return nil
	}
	if m.media != nil && !m.media.dead.Load() {
		m.mediaTarget = 1
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()
	media, err := m.openMedia() // This takes a moment: the sound goes on meanwhile.
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.media != nil {
		m.media.Close()
	}
	m.media, m.mediaTarget, m.mediaPeak = media, 1, 0
	return nil
}

// MediaState says whether Sona Media Center is gone, and the loudest it gave
// since this was asked last.
func (m *Mixer) MediaState() (gone bool, peak float32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	peak, m.mediaPeak = m.mediaPeak, 0
	return m.media == nil || m.media.dead.Load(), peak
}

// SetLevels sets how loud the music stays under the voice (0 to 1), and
// whether the person hears their own voice.
func (m *Mixer) SetLevels(under float32, hearMic bool) {
	m.mu.Lock()
	m.under, m.hearMic = under, hearMic
	m.mu.Unlock()
}

// Dim lowers the show for the person only, while they listen to something
// else on the same output.
func (m *Mixer) Dim(on bool) {
	m.mu.Lock()
	m.dim = on
	m.mu.Unlock()
}

// Shutdown stops the sound loop and everything it started.
func (m *Mixer) Shutdown() {
	close(m.stop)
	<-m.stopped
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, v := range m.voices {
		if v.next != nil {
			v.next.Close()
		}
		v.Close()
	}
	if m.mic != nil {
		m.mic.Close()
	}
	if m.media != nil {
		m.media.Close()
	}
	for _, o := range []*output{m.Program, m.Monitor, m.Cue} {
		o.Shut()
	}
}
