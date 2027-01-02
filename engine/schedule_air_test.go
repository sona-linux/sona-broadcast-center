package main

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"
)

func (r *rig) chosen(id int64) {
	r.t.Helper()
	r.must(request{Do: "set", Settings: []byte(fmt.Sprintf(`{"schedule_station": %d}`, id))})
}

func listed(a map[string]any, what string) string { return fmt.Sprint(a[what]) }

// The schedule goes to the station that was chosen for it, and only then.
func TestTheScheduleGoesOnTheAir(t *testing.T) {
	r, dir := newRig(t), t.TempDir()
	r.s.aside = func(work func()) { go work() }
	r.s.retryFirst = 50 * time.Millisecond
	busy := "HTTP/1.0 403 Forbidden\r\n\r\nMountpoint in use"
	one, two, three := newServer(t, taken), newServer(t, busy, taken), newServer(t, taken)
	a, b, c := r.named(one, "x", "One"), r.named(two, "x", "Two"), r.named(three, "x", "Three")
	r.must(request{Do: "station-use", Station: b}) // Two is not used: only for the schedule.
	r.plan(Entry{Name: "News", Paths: []string{song(t, dir, "one", 30, 0.1, 0)}, Take: takeAll})
	r.s.set.RecordOnAir = true

	// Nothing was chosen.
	if x := r.must(request{Do: "schedule-start"}); x["connecting"] != nil || len(r.s.streams) != 0 {
		t.Fatal(x)
	}
	// Started with the computer. The station is busy at first.
	r.chosen(b)
	if x := r.must(request{Do: "schedule-start"}); listed(x, "connecting") != "[Two]" {
		t.Fatal(x)
	}
	if n := r.until("stream-on"); n.Station != "Two" || len(r.s.streams) != 1 {
		t.Fatal(n, len(r.s.streams))
	}
	if r.s.recorder != nil {
		t.Error("the schedule is recorded as a show")
	}
	// The schedule is switched off for a live show, on One.
	r.must(request{Do: "schedule-use"})
	if len(r.s.streams) != 1 {
		t.Error("switching it off went off the air")
	}
	r.must(request{Do: "broadcast"})
	r.s.connect(r.s.station(a))
	r.until("stream-on")
	if x := r.must(request{Do: "schedule-use", On: true}); listed(x, "connecting") != "[Two]" || listed(x, "connected") != "[One]" {
		t.Error(x)
	}
	if r.s.streams[a] == nil || r.s.streams[b] == nil || r.s.streams[c] != nil {
		t.Error("not where it should be")
	}
	// Everything that is used.
	r.must(request{Do: "schedule-use"})
	r.must(request{Do: "broadcast"})
	r.chosen(allUsed)
	if x := r.must(request{Do: "schedule-use", On: true}); listed(x, "connecting") != "[One Three]" {
		t.Error(x)
	}
	r.must(request{Do: "broadcast"})
	// One that is removed is not chosen any more, whoever gets its number.
	r.chosen(c)
	r.must(request{Do: "station-remove", Station: c})
	if r.s.set.ScheduleStation != 0 {
		t.Error("it goes to a station that is gone")
	}
	r.chosen(77)
	if r.s.set.ScheduleStation != 0 {
		t.Error("it goes to a station that never was")
	}
	// Without a password, and with a schedule that is off.
	r.chosen(a)
	var kept Settings
	if b, _ := os.ReadFile(r.s.settingsFile); json.Unmarshal(b, &kept) != nil || kept.ScheduleStation != a {
		t.Error("it is not kept")
	}
	delete(r.s.passwords, r.s.station(a).key())
	r.must(request{Do: "schedule-start"})
	if n := r.said("stream-refused"); len(n) != 1 || n[0].Station != "One" || n[0].Why != "no-password" {
		t.Error(n)
	}
	r.s.passwords[r.s.station(a).key()] = "x"
	r.must(request{Do: "schedule-use"})
	if x := r.must(request{Do: "schedule-start"}); x["on"] != false || len(r.s.streams) != 0 {
		t.Error("it went on the air, and the schedule is off")
	}
}

// A label is for the person only: nobody is cut off when it changes.
func TestLabels(t *testing.T) {
	r := newRig(t)
	r.s.aside = func(work func()) { go work() }
	v := newServer(t, taken)
	id := r.named(v, "x", "Public")
	r.must(request{Do: "broadcast", On: true})
	r.until("stream-on")
	before := r.s.streams[id]
	password := "x"
	a := r.must(request{Do: "station", Station: id, Password: &password, Settings: []byte(`{"label": " Mine\n"}`)})
	if a["connecting"] != false || r.s.streams[id] != before || before.name != "Mine" {
		t.Error(a, before.name)
	}
	if st := r.s.station(id); st.called() != "Mine" || st.Name != "Public" {
		t.Error(st)
	}
	// What listeners get is connected anew, also when the station is not used.
	r.s.station(id).Use = false
	a = r.must(request{Do: "station", Station: id, Settings: []byte(`{"name": "Other"}`)})
	if a["connecting"] != true || r.s.streams[id] == nil || r.s.streams[id] == before {
		t.Error(a)
	}
	r.must(request{Do: "broadcast"})
	if a := r.must(request{Do: "station", Station: id, Settings: []byte(`{"label": ""}`)}); a["connecting"] != false || r.s.station(id).called() != "Other" {
		t.Error(a)
	}
}

// Going on the air again adds what is missing, and leaves the others alone.
func TestBroadcastAddsTheMissing(t *testing.T) {
	r := newRig(t)
	r.s.aside = func(work func()) { go work() }
	v := newServer(t, taken)
	one, two := r.named(v, "x", "One"), r.named(v, "x", "Two")
	r.s.connect(r.s.station(one))
	r.until("stream-on")
	before := r.s.streams[one]
	r.must(request{Do: "broadcast", On: true})
	if r.s.streams[one] != before || r.s.streams[two] == nil {
		t.Error(r.s.streams)
	}
	r.must(request{Do: "broadcast"})
}
