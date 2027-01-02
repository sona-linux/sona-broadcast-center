package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// Settings is what the person chose, in ~/.config/sona-broadcast/settings.json.
type Settings struct {
	HearOn      string            `json:"hear_on"`           // where the person hears the show; "" is the computer's choice
	ListenOn    string            `json:"listen_on"`         // where they listen ahead
	Microphone  string            `json:"microphone"`        // "" is the computer's choice
	AlsoTo      string            `json:"also_to"`           // the finished show also goes there; "" is nowhere
	Overlap     float64           `json:"overlap"`           // seconds a song starts before the sound of the last one ends
	Fade        float64           `json:"fade"`              // seconds a song takes to go when it is stopped
	UnderVoice  float64           `json:"under_voice"`       // percent of its loudness the music keeps under the voice
	HearMic     bool              `json:"hear_mic"`          // the person hears their own voice
	EndWarning  float64           `json:"end_warning"`       // seconds before the end of a song; 0 is never
	MicReminder float64           `json:"mic_reminder"`      // seconds an open microphone may stay so; 0 is for ever
	Jingles     map[string]string `json:"jingles"`           // "1" to "24", and the file
	Stations    []Station         `json:"stations"`          // where the show is sent; the passwords are in a file of their own
	OldStation  *Station          `json:"station,omitempty"` // of version 0.1.0, which knew only one
	AllButtons  bool              `json:"all_buttons"`       // the window shows a button for everything

	RecordFolder string `json:"record_folder"` // where recordings go; "" is Sona Broadcasts in the music folder
	RecordAs     string `json:"record_as"`     // a key of recordings
	RecordOnAir  bool   `json:"record_on_air"` // each broadcast is recorded by itself

	ScheduleOff     bool    `json:"schedule_off"`     // the whole schedule rests
	ScheduleStation int64   `json:"schedule_station"` // where it goes on the air by itself: a station, allUsed, or 0 for nowhere
	Muted           bool    `json:"muted"`            // the person does not hear the show
	ProgressBeeps   bool    `json:"progress_beeps"`   // while a song plays and no window is in front
	ProgressSeconds float64 `json:"progress_seconds"` // between two of them

	KeepPlaylists float64 `json:"keep_playlists"` // days until a playlist that was made for an hour is deleted; 0 is never
}

func defaults() Settings {
	return Settings{Fade: 1.5, UnderVoice: 25, EndWarning: 10, MicReminder: 120,
		Jingles: map[string]string{}, RecordAs: "mp3-192", KeepPlaylists: 7,
		ProgressBeeps: true, ProgressSeconds: 5}
}

// tidy brings numbers that make no sense back to where they do.
func (s *Settings) tidy() {
	s.Overlap = min(max(s.Overlap, 0), 15)
	s.Fade = min(max(s.Fade, 0), 15)
	s.UnderVoice = min(max(s.UnderVoice, 0), 100)
	s.EndWarning = min(max(s.EndWarning, 0), 120)
	s.MicReminder = min(max(s.MicReminder, 0), 3600)
	s.ProgressSeconds = min(max(s.ProgressSeconds, 1), 60)
	s.KeepPlaylists = min(max(s.KeepPlaylists, 0), 365)
	if _, known := recordings[s.RecordAs]; !known {
		s.RecordAs = defaults().RecordAs
	}
	if !filepath.IsAbs(s.RecordFolder) {
		s.RecordFolder = ""
	}
	for i := range s.Stations {
		s.Stations[i].tidy()
	}
	if id := s.ScheduleStation; id != allUsed && !slices.ContainsFunc(s.Stations, func(st Station) bool { return st.ID == id }) {
		s.ScheduleStation = 0
	}
	if s.Stations == nil {
		s.Stations = []Station{}
	}
	if s.Jingles == nil {
		s.Jingles = map[string]string{}
	}
}

// Kept is the show as it was when the engine last ended, in
// ~/.local/state/sona-broadcast/show.json.
type Kept struct {
	Lines     []*Line `json:"lines"`
	Position  int     `json:"position"`
	Automatic bool    `json:"automatic"`
}

// readJSON reads a file into v. A file that is not there is no error. One that
// can't be understood is put aside under another name, so that nothing of the
// person's is lost, and its new name is returned.
func readJSON(path string, v any) (aside string, err error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if err = json.Unmarshal(b, v); err == nil {
		return "", nil
	}
	for n := 1; ; n++ {
		aside = fmt.Sprintf("%s.unreadable-%d", path, n)
		if _, e := os.Lstat(aside); os.IsNotExist(e) {
			return aside, os.Rename(path, aside)
		}
	}
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeWhole(path, append(b, '\n'), 0o600)
}

// writeWhole replaces a file in one step. After a crash or a power cut there
// is the old file or the new one, never half of one.
func writeWhole(path string, b []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
