package control

import (
	"context"
	"errors"
	"testing"
	"time"
)

// waitAsked waits until the cache's read for camera has finished.
func waitAsked(t *testing.T, b *batteryCache, camera string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		b.mu.Lock()
		r := b.m[camera]
		done := r != nil && !r.asking && !r.asked.IsZero()
		b.mu.Unlock()
		if done {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the read never finished")
}

func TestABatteryReadingCarriesWhenItWasRead(t *testing.T) {
	var b batteryCache
	read := func(context.Context) (int, error) { return 42, nil }
	if lvl, got := b.level("cam", time.Second, read); lvl != -1 || !got.IsZero() {
		t.Fatalf("before the first reading: %d at %v, want -1 and no time", lvl, got)
	}
	waitAsked(t, &b, "cam")
	lvl, got := b.level("cam", time.Second, read)
	if lvl != 42 || got.IsZero() {
		t.Fatalf("after the reading: %d at %v, want 42 and its time", lvl, got)
	}
}

func TestAFailedOrEmptyBatteryReadKeepsThePreviousOne(t *testing.T) {
	var b batteryCache
	b.level("cam", time.Second, func(context.Context) (int, error) { return 80, nil })
	waitAsked(t, &b, "cam")
	_, first := b.level("cam", time.Second, nil)

	for _, read := range []func(context.Context) (int, error){
		func(context.Context) (int, error) { return -1, errors.New("no answer") },
		func(context.Context) (int, error) { return -1, nil }, // an awake camera's search
	} {
		b.mu.Lock()
		b.m["cam"].asked = time.Time{} // stale, so the next call reads again
		b.mu.Unlock()
		b.level("cam", time.Second, read)
		waitAsked(t, &b, "cam")
		if lvl, got := b.level("cam", time.Second, nil); lvl != 80 || !got.Equal(first) {
			t.Fatalf("after a read with no level: %d at %v, want 80 at %v", lvl, got, first)
		}
	}
}
