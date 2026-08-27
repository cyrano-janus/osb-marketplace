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

// Log ist ein thread-sicherer Ringpuffer von Entries.
type Log struct {
	mu      sync.Mutex
	entries []Entry
	max     int
}

var std = New(200)

// Std liefert den globalen Request-Log.
func Std() *Log { return std }

// New erzeugt einen Ringpuffer mit max Einträgen.
func New(max int) *Log {
	if max < 1 {
		max = 1
	}
	return &Log{max: max, entries: make([]Entry, 0, max)}
}

// Add hängt einen Entry an und verwirft den ältesten bei Überlauf.
func (l *Log) Add(e Entry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) == l.max {
		copy(l.entries, l.entries[1:])
		l.entries[l.max-1] = e
		return
	}
	l.entries = append(l.entries, e)
}

// List gibt eine Kopie aller Entries zurück (älteste zuerst).
func (l *Log) List() []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Entry, len(l.entries))
	copy(out, l.entries)
	return out
}
