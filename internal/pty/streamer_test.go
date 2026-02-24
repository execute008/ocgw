package pty

import (
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

// waitForMessage reads a single message from ch with a timeout.
// Returns the data received or fails the test if the timeout expires.
func waitForMessage(t *testing.T, ch <-chan []byte, timeout time.Duration) []byte {
	t.Helper()
	select {
	case data := <-ch:
		return data
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for message after %v", timeout)
		return nil
	}
}

// startWithPipe creates an os.Pipe and starts the streamer by opening
// /proc/self/fd/<N> (the read end). Returns the write end for test data
// injection. Skips the test if /proc/self/fd is not available.
func startWithPipe(t *testing.T, s *Streamer) *os.File {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	// Use /proc/self/fd/<N> to get a named path for the read end.
	path := fmt.Sprintf("/proc/self/fd/%d", r.Fd())
	if _, err := os.Stat(path); err != nil {
		r.Close()
		w.Close()
		t.Skipf("/proc/self/fd not available: %v", err)
	}
	if err := s.Start(path); err != nil {
		r.Close()
		w.Close()
		t.Fatalf("Start(%s): %v", path, err)
	}
	// Close our copy of the read end; the streamer now owns its own fd.
	r.Close()
	return w
}

func TestStreamer_SubscribeUnsubscribe(t *testing.T) {
	s := NewStreamer("test-session")

	sub1 := NewSubscriber("sub-1", func() {})
	sub2 := NewSubscriber("sub-2", func() {})

	s.Subscribe(sub1)
	s.Subscribe(sub2)
	if got := s.SubscriberCount(); got != 2 {
		t.Fatalf("SubscriberCount = %d, want 2", got)
	}

	s.Unsubscribe("sub-1")
	if got := s.SubscriberCount(); got != 1 {
		t.Fatalf("SubscriberCount = %d after unsubscribe, want 1", got)
	}

	s.Unsubscribe("sub-2")
	if got := s.SubscriberCount(); got != 0 {
		t.Fatalf("SubscriberCount = %d after unsubscribe both, want 0", got)
	}
}

func TestStreamer_BroadcastToMultipleSubscribers(t *testing.T) {
	s := NewStreamer("test-session")

	// Subscribe 3 subscribers.
	subs := make([]*Subscriber, 3)
	for i := range subs {
		subs[i] = NewSubscriber(fmt.Sprintf("sub-%d", i), func() {})
		s.Subscribe(subs[i])
	}

	// Test broadcast directly (same package access).
	testData := []byte("hello all subscribers")
	s.broadcast(testData)

	for i, sub := range subs {
		got := waitForMessage(t, sub.C(), time.Second)
		if string(got) != string(testData) {
			t.Errorf("subscriber %d: got %q, want %q", i, got, testData)
		}
	}
}

func TestStreamer_SlowSubscriberEviction(t *testing.T) {
	s := NewStreamer("test-session")

	slowEvicted := make(chan struct{}, 1)
	slowSub := NewSubscriber("slow", func() {
		select {
		case slowEvicted <- struct{}{}:
		default:
		}
	})
	s.Subscribe(slowSub)

	fastSub := NewSubscriber("fast", func() {})
	s.Subscribe(fastSub)

	// Fill slow subscriber's channel buffer (capacity 256).
	for i := 0; i < 256; i++ {
		s.broadcast([]byte("msg"))
	}

	// Next broadcast should trigger closeSlow on slow subscriber
	// because the channel is now full.
	s.broadcast([]byte("overflow"))

	// Wait for the slow eviction callback to fire (runs in a goroutine).
	select {
	case <-slowEvicted:
		// OK — closeSlow was called.
	case <-time.After(2 * time.Second):
		t.Fatal("closeSlow was not called on slow subscriber within timeout")
	}

	// Drain fast subscriber's buffered messages first.
	drained := 0
	for {
		select {
		case <-fastSub.C():
			drained++
		default:
			goto doneDrain
		}
	}
doneDrain:
	if drained < 257 {
		t.Logf("drained %d messages from fast subscriber", drained)
	}

	// Fast subscriber should still receive new data after slow one was evicted.
	s.broadcast([]byte("after-eviction"))
	got := waitForMessage(t, fastSub.C(), time.Second)
	if string(got) != "after-eviction" {
		t.Errorf("fast subscriber got %q after eviction, want %q", got, "after-eviction")
	}
}

func TestStreamer_StartStop(t *testing.T) {
	s := NewStreamer("test-session")

	sub := NewSubscriber("sub-1", func() {})
	s.Subscribe(sub)

	w := startWithPipe(t, s)

	if !s.IsRunning() {
		t.Fatal("streamer should be running after Start()")
	}

	// Write test data to the pipe.
	testData := []byte("pty output data")
	if _, err := w.Write(testData); err != nil {
		t.Fatalf("writing to pipe: %v", err)
	}

	// Subscriber should receive the data.
	got := waitForMessage(t, sub.C(), 2*time.Second)
	if string(got) != string(testData) {
		t.Errorf("subscriber got %q, want %q", got, testData)
	}

	// Stop the streamer.
	s.Stop()

	// Close the write end — this unblocks the read in readLoop, allowing it to exit.
	w.Close()

	// Give the readLoop goroutine time to exit.
	time.Sleep(200 * time.Millisecond)

	// After Stop + pipe close, the readLoop should have exited.
	// No more messages should arrive.
	select {
	case <-sub.C():
		// Possible residual data from close — acceptable.
	case <-time.After(200 * time.Millisecond):
		// No message — expected after stop.
	}
}

func TestStreamer_StartAlreadyRunning(t *testing.T) {
	s := NewStreamer("test-session")
	w := startWithPipe(t, s)
	defer func() {
		s.Stop()
		w.Close()
	}()

	// Second Start should return ErrAlreadyRunning.
	err := s.Start("/dev/null")
	if err != ErrAlreadyRunning {
		t.Errorf("second Start error = %v, want ErrAlreadyRunning", err)
	}
}

func TestStreamer_ConcurrentSubscribeUnsubscribe(t *testing.T) {
	s := NewStreamer("test-session")

	const goroutines = 20
	var wg sync.WaitGroup
	wg.Add(goroutines)

	// Broadcast concurrently while subscribers join and leave.
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-done:
				return
			default:
				s.broadcast([]byte("concurrent data"))
				time.Sleep(time.Millisecond)
			}
		}
	}()

	for i := 0; i < goroutines; i++ {
		go func(id int) {
			defer wg.Done()
			sub := NewSubscriber(fmt.Sprintf("sub-%d", id), func() {})
			s.Subscribe(sub)

			// Read a few messages.
			for j := 0; j < 3; j++ {
				select {
				case <-sub.C():
				case <-time.After(500 * time.Millisecond):
				}
			}

			s.Unsubscribe(sub.id)
		}(i)
	}

	wg.Wait()
	close(done)

	// If we get here without panics or deadlocks, the test passes.
	// The -race flag will catch data races.
}

func TestStreamer_DataCopyIntegrity(t *testing.T) {
	// This test verifies that the readLoop copies data before broadcasting,
	// so subsequent reads don't corrupt data already sent to subscribers.
	// We use a pipe-based approach to exercise the full readLoop pipeline.
	s := NewStreamer("test-session")

	sub := NewSubscriber("sub-1", func() {})
	s.Subscribe(sub)

	w := startWithPipe(t, s)

	// Write first chunk.
	if _, err := w.Write([]byte("first")); err != nil {
		t.Fatalf("write first: %v", err)
	}
	got1 := waitForMessage(t, sub.C(), 2*time.Second)
	if string(got1) != "first" {
		t.Fatalf("got %q, want %q", got1, "first")
	}

	// Write second chunk — the readLoop reuses its internal buffer,
	// so without the copy in readLoop, got1 would be corrupted.
	if _, err := w.Write([]byte("second")); err != nil {
		t.Fatalf("write second: %v", err)
	}
	got2 := waitForMessage(t, sub.C(), 2*time.Second)
	if string(got2) != "second" {
		t.Fatalf("got %q, want %q", got2, "second")
	}

	// Verify first message is still intact (not corrupted by buffer reuse).
	if string(got1) != "first" {
		t.Errorf("first message corrupted after second read: got %q, want %q", got1, "first")
	}

	s.Stop()
	w.Close()
}
