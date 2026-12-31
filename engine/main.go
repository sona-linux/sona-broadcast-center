// The sound part of Sona Broadcast Center. It owns the show, and runs in the
// background, so that the show goes on when the window is gone. The window
// starts it, and talks to it over a socket (link.go).
//
// Copyright (C) 2026 Chase and the Sona team. GPL-3.0-or-later.
package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "sona-broadcast-engine:", err)
		os.Exit(1)
	}
}

// folder is where a kind of file belongs: what the variable says, or the usual
// place in the home folder.
func folder(variable string, usual ...string) string {
	if d := os.Getenv(variable); filepath.IsAbs(d) {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(append([]string{home}, usual...)...)
}

func run() error {
	runtime := os.Getenv("XDG_RUNTIME_DIR")
	if runtime == "" {
		return errors.New("there is no XDG_RUNTIME_DIR, where the socket belongs")
	}
	socket := filepath.Join(runtime, "sona-broadcast.sock")

	// One engine for each person. The lock goes with the process, so a crash
	// leaves nothing in the way.
	lock, err := os.OpenFile(socket+".lock", os.O_CREATE|os.O_RDWR|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("it runs already")
	}
	os.Remove(socket)
	syscall.Umask(0o077)
	l, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	defer l.Close()

	s := NewShow(NewMixer(),
		filepath.Join(folder("XDG_CONFIG_HOME", ".config"), "sona-broadcast", "settings.json"),
		filepath.Join(folder("XDG_STATE_HOME", ".local", "state"), "sona-broadcast", "show.json"))
	s.Load()
	for _, name := range []string{"monitor", "cue", "program"} {
		s.openOutput(name)
	}
	ended := make(chan os.Signal, 1)
	signal.Notify(ended, syscall.SIGTERM, syscall.SIGINT)
	signal.Ignore(syscall.SIGHUP) // The window's terminal may close. The show goes on.
	go func() {
		<-ended
		s.post <- func() { s.over = true }
	}()
	go s.Serve(l)
	s.Run()
	return nil
}
