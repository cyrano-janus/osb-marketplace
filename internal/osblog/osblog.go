// Package osblog zeichnet jede OSB-Broker-Anfrage des Marketplace auf.
package osblog

import (
	"sync"
	"time"
)

// Entry ist ein protokollierter Broker-Aufruf.
type Entry struct {
	Time     time.Time `json:"time"`
	Method   string    `json:"method"`
	Path     string    `json:"path"`
	Status   int       `json:"status"`
	Duration int64     `json:"duration_ms"` // Millisekunden
	Error    string    `json:"error,omitempty"`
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
