// Package osblog zeichnet jede OSB-Broker-Anfrage des Marketplace auf.
package osblog

import (
	"sync"
	"time"
)

// Entry ist ein protokollierter Broker-Aufruf.
type Entry struct {
	Time      time.Time `json:"time"`
	Method    string    `json:"method"`
	Path      string    `json:"path"`
	Status    int       `json:"status"`
	Duration  int64     `json:"duration_ms"` // Millisekunden
	Error     string    `json:"error,omitempty"`
	CFCommand string    `json:"cf_command,omitempty"` // CF-CLI-Äquivalent
}

// CFCommand beschreibt einen CF-CLI-Befehl für den Log.
type CFCommand struct {
	Cmd  string // z.B. "create-service"
	Args []string
}

// String rendert den Befehl als "cf <cmd> <args...>".
func (c CFCommand) String() string {
	if c.Cmd == "" {
		return ""
	}
	return "cf " + c.Cmd + " " + joinArgs(c.Args)
}

func joinArgs(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		if containsSpace(a) {
			out[i] = `"` + a + `"`
		} else {
			out[i] = a
		}
	}
	return join(out)
}

func containsSpace(s string) bool {
	for _, r := range s {
		if r == ' ' {
			return true
		}
	}
	return false
}

func join(parts []string) string {
	s := ""
	for i, p := range parts {
		if i > 0 {
			s += " "
		}
		s += p
	}
	return s
}

// SetCF hinterlegt das CF-Äquivalent im globalen Log (Aufruf vor dem Broker-Call).
var pending = struct {
	sync.Mutex
	m map[string]CFCommand // key: method+path
}{m: map[string]CFCommand{}}

// Annotate merkt sich das CF-Kommando für den nächsten Aufruf mit method+path.
func (l *Log) Annotate(method, path string, cmd CFCommand) {
	pending.Lock()
	pending.m[method+" "+path] = cmd
	pending.Unlock()
}

// TakeCF holt (und entfernt) das gemerkte Kommando.
func (l *Log) TakeCF(method, path string) CFCommand {
	pending.Lock()
	defer pending.Unlock()
	key := method + " " + path
	cmd := pending.m[key]
	delete(pending.m, key)
	return cmd
}

// Log ist ein thread-sicherer Ringpuffer von Entries.
type Log struct {
	mu      sync.Mutex
	entries []Entry
	max     int
	next    chan func([]Entry) []Entry // serialisiert via Do
	notify  []func(Entry)
}

var std = New(200)

// Std liefert den globalen Request-Log.
func Std() *Log { return std }

// New erzeugt einen Ringpuffer mit max Einträgen.
func New(max int) *Log {
	return &Log{max: max, next: make(chan func([]Entry) []Entry, 1)}
}

// Add hängt einen Entry an und verwirft den ältesten bei Überlauf.
func (l *Log) Add(e Entry) {
	l.mu.Lock()
	l.entries = append(l.entries, e)
	if len(l.entries) > l.max {
		l.entries = l.entries[len(l.entries)-l.max:]
	}
	subs := append([]func(Entry){}, l.notify...)
	l.mu.Unlock()
	for _, fn := range subs {
		fn(e)
	}
}

// List gibt eine Kopie aller Entries zurück (älteste zuerst).
func (l *Log) List() []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Entry, len(l.entries))
	copy(out, l.entries)
	return out
}
