package session

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

// testSession creates a session with predictable fields for test assertions.
func testSession(id string) *Session {
	return &Session{
		ID:        id,
		Name:      "test-" + id,
		Workdir:   "/tmp/" + id,
		CreatedAt: time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC),
	}
}

func TestRegistry_AddAndGet(t *testing.T) {
	r := NewRegistry()
	s := testSession("s-aaa111")

	r.Add(s)

	got, ok := r.Get("s-aaa111")
	if !ok {
		t.Fatal("Get returned false for added session")
	}
	if got.ID != s.ID || got.Name != s.Name || got.Workdir != s.Workdir {
		t.Errorf("Get returned %+v, want %+v", got, s)
	}

	// Non-existent ID returns nil, false
	got2, ok2 := r.Get("s-nonexistent")
	if ok2 {
		t.Error("Get returned true for non-existent session")
	}
	if got2 != nil {
		t.Errorf("Get returned %v for non-existent session, want nil", got2)
	}
}

func TestRegistry_Remove(t *testing.T) {
	r := NewRegistry()
	s := testSession("s-bbb222")

	r.Add(s)

	// Verify it exists
	if _, ok := r.Get("s-bbb222"); !ok {
		t.Fatal("session not found after Add")
	}

	r.Remove("s-bbb222")

	// Verify it's gone
	got, ok := r.Get("s-bbb222")
	if ok {
		t.Error("Get returned true after Remove")
	}
	if got != nil {
		t.Errorf("Get returned %v after Remove, want nil", got)
	}

	// Remove non-existent should not panic
	r.Remove("s-nonexistent")
}

func TestRegistry_List(t *testing.T) {
	r := NewRegistry()
	ids := []string{"s-aaa111", "s-bbb222", "s-ccc333"}
	for _, id := range ids {
		r.Add(testSession(id))
	}

	list := r.List()
	if len(list) != 3 {
		t.Fatalf("List() returned %d sessions, want 3", len(list))
	}

	// Order is non-deterministic, use map for checking
	found := make(map[string]bool)
	for _, s := range list {
		found[s.ID] = true
	}
	for _, id := range ids {
		if !found[id] {
			t.Errorf("List() missing session %q", id)
		}
	}
}

func TestRegistry_Count(t *testing.T) {
	r := NewRegistry()

	if r.Count() != 0 {
		t.Errorf("empty registry Count() = %d, want 0", r.Count())
	}

	r.Add(testSession("s-aaa111"))
	r.Add(testSession("s-bbb222"))
	r.Add(testSession("s-ccc333"))

	if r.Count() != 3 {
		t.Errorf("Count() after 3 adds = %d, want 3", r.Count())
	}

	r.Remove("s-bbb222")

	if r.Count() != 2 {
		t.Errorf("Count() after 1 remove = %d, want 2", r.Count())
	}
}

func TestRegistry_AddOverwrite(t *testing.T) {
	r := NewRegistry()

	s1 := testSession("s-aaa111")
	s1.Name = "first"
	r.Add(s1)

	s2 := testSession("s-aaa111")
	s2.Name = "second"
	r.Add(s2)

	got, ok := r.Get("s-aaa111")
	if !ok {
		t.Fatal("Get returned false after overwrite")
	}
	if got.Name != "second" {
		t.Errorf("Get().Name = %q after overwrite, want %q", got.Name, "second")
	}
	if r.Count() != 1 {
		t.Errorf("Count() after overwrite = %d, want 1", r.Count())
	}
}

func TestAddIfUnderLimit_UnderLimit(t *testing.T) {
	r := NewRegistry()
	s := testSession("s-aaa111")

	added := r.AddIfUnderLimit(s, 3)
	if !added {
		t.Error("AddIfUnderLimit returned false when under limit")
	}

	got, ok := r.Get("s-aaa111")
	if !ok {
		t.Fatal("session not retrievable after AddIfUnderLimit")
	}
	if got.ID != s.ID {
		t.Errorf("Get().ID = %q, want %q", got.ID, s.ID)
	}
}

func TestAddIfUnderLimit_AtLimit(t *testing.T) {
	r := NewRegistry()

	// Fill to capacity
	r.Add(testSession("s-aaa111"))
	r.Add(testSession("s-bbb222"))
	r.Add(testSession("s-ccc333"))

	// Try to add one more at limit
	s := testSession("s-ddd444")
	added := r.AddIfUnderLimit(s, 3)
	if added {
		t.Error("AddIfUnderLimit returned true at limit")
	}
	if r.Count() != 3 {
		t.Errorf("Count() = %d after rejected add, want 3", r.Count())
	}

	// Verify the rejected session is not in registry
	if _, ok := r.Get("s-ddd444"); ok {
		t.Error("rejected session found in registry")
	}
}

func TestAddIfUnderLimit_Concurrent(t *testing.T) {
	const maxSessions = 10
	const goroutines = 20

	r := NewRegistry()
	var wg sync.WaitGroup
	wg.Add(goroutines)

	for i := 0; i < goroutines; i++ {
		go func(idx int) {
			defer wg.Done()
			s := testSession(fmt.Sprintf("s-%06x", idx))
			r.AddIfUnderLimit(s, maxSessions)
		}(i)
	}

	wg.Wait()

	count := r.Count()
	if count > maxSessions {
		t.Errorf("Count() = %d after concurrent AddIfUnderLimit, want <= %d", count, maxSessions)
	}
	if count == 0 {
		t.Error("Count() = 0 after concurrent AddIfUnderLimit, expected some sessions added")
	}
}

func TestRegistry_ConcurrentReadWrite(t *testing.T) {
	r := NewRegistry()

	// Pre-populate with some sessions
	for i := 0; i < 5; i++ {
		r.Add(testSession(fmt.Sprintf("s-pre%03d", i)))
	}

	var wg sync.WaitGroup
	stop := make(chan struct{})

	// Writer goroutines: Add
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			n := 0
			for {
				select {
				case <-stop:
					return
				default:
					r.Add(testSession(fmt.Sprintf("s-w%d-%04d", idx, n)))
					n++
				}
			}
		}(i)
	}

	// Reader goroutines: Get, List, Count
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					r.Get(fmt.Sprintf("s-pre%03d", idx))
					r.List()
					r.Count()
				}
			}
		}(i)
	}

	// Remover goroutines
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			n := 0
			for {
				select {
				case <-stop:
					return
				default:
					r.Remove(fmt.Sprintf("s-w%d-%04d", idx, n))
					n++
				}
			}
		}(i)
	}

	// Let it run for 100ms then signal stop
	time.Sleep(100 * time.Millisecond)
	close(stop)
	wg.Wait()

	// Test passes if no race detector violations occurred
	// (run with -race flag)
}
