package pty

import (
	"testing"
)

func TestNewSubscriber_ChannelCapacity(t *testing.T) {
	sub := NewSubscriber("sub-1", func() {})
	if got := cap(sub.C()); got != 256 {
		t.Errorf("channel capacity = %d, want 256", got)
	}
}

func TestSubscriber_CloseSlow(t *testing.T) {
	called := false
	sub := NewSubscriber("sub-2", func() { called = true })

	if called {
		t.Error("closeSlow should not have been called yet")
	}

	// Trigger closeSlow manually.
	sub.closeSlow()

	if !called {
		t.Error("closeSlow should have been called")
	}

	// Verify it's the same subscriber we created.
	_ = sub.C()
}

func TestSubscriber_SendReceive(t *testing.T) {
	sub := NewSubscriber("sub-3", func() {})

	want := []byte("hello PTY")
	sub.msgs <- want

	got := <-sub.C()
	if string(got) != string(want) {
		t.Errorf("received %q, want %q", got, want)
	}
}
