package osblog

import (
	"sync"
	"testing"
	"time"
)

func TestRingBufferDropsOldest(t *testing.T) {
	l := New(3)
	for i := 0; i < 5; i++ {
		l.Add(Entry{Path: string(rune('a' + i))})
	}
	got := l.List()
	if len(got) != 3 {
		t.Fatalf("Länge = %d, erwartet 3", len(got))
	}
	for i, want := range []string{"c", "d", "e"} {
		if got[i].Path != want {
			t.Errorf("Eintrag %d = %q, erwartet %q", i, got[i].Path, want)
		}
	}
}

func TestListReturnsCopy(t *testing.T) {
	l := New(2)
	l.Add(Entry{Path: "/v2/catalog"})
	out := l.List()
	out[0].Path = "manipuliert"
	if l.List()[0].Path != "/v2/catalog" {
		t.Error("List gibt den internen Slice heraus")
	}
}

func TestNewClampsMax(t *testing.T) {
	l := New(0)
	l.Add(Entry{Path: "a"})
	l.Add(Entry{Path: "b"})
	if got := l.List(); len(got) != 1 || got[0].Path != "b" {
		t.Errorf("List = %+v", got)
	}
}

func TestStdIsShared(t *testing.T) {
	if Std() != Std() {
		t.Error("Std liefert verschiedene Instanzen")
	}
}

func TestConcurrentAddAndList(t *testing.T) {
	l := New(50)
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); l.Add(Entry{Time: time.Now(), Path: "/v2/catalog"}) }()
		go func() { defer wg.Done(); l.List() }()
	}
	wg.Wait()
	if len(l.List()) != 50 {
		t.Errorf("Länge = %d, erwartet 50", len(l.List()))
	}
}
