package session

import (
	"encoding/json"
	"regexp"
	"testing"
	"time"
)

func TestGenerateID_Format(t *testing.T) {
	re := regexp.MustCompile(`^s-[0-9a-f]{6}$`)
	for i := 0; i < 100; i++ {
		id, err := GenerateID()
		if err != nil {
			t.Fatalf("iteration %d: GenerateID() returned error: %v", i, err)
		}
		if !re.MatchString(id) {
			t.Errorf("iteration %d: GenerateID() = %q, want match for %s", i, id, re.String())
		}
	}
}

func TestGenerateID_Uniqueness(t *testing.T) {
	seen := make(map[string]bool, 1000)
	for i := 0; i < 1000; i++ {
		id, err := GenerateID()
		if err != nil {
			t.Fatalf("iteration %d: GenerateID() returned error: %v", i, err)
		}
		if seen[id] {
			t.Fatalf("duplicate ID %q at iteration %d", id, i)
		}
		seen[id] = true
	}
}

func TestGenerateID_Prefix(t *testing.T) {
	id, err := GenerateID()
	if err != nil {
		t.Fatalf("GenerateID() returned error: %v", err)
	}
	if len(id) < 2 || id[:2] != "s-" {
		t.Errorf("GenerateID() = %q, want prefix \"s-\"", id)
	}
}

func TestSessionJSONTags(t *testing.T) {
	s := Session{
		ID:        "s-abc123",
		Name:      "test-session",
		Workdir:   "/tmp/work",
		CreatedAt: time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC),
	}

	data, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("json.Marshal(Session) error: %v", err)
	}

	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("json.Unmarshal error: %v", err)
	}

	wantKeys := []string{"id", "name", "workdir", "created_at"}
	if len(m) != len(wantKeys) {
		t.Fatalf("JSON has %d keys, want %d; got keys: %v", len(m), len(wantKeys), keys(m))
	}
	for _, k := range wantKeys {
		if _, ok := m[k]; !ok {
			t.Errorf("JSON missing key %q; got keys: %v", k, keys(m))
		}
	}
}

func TestSessionWithStatusJSON(t *testing.T) {
	sws := SessionWithStatus{
		Session: Session{
			ID:        "s-abc123",
			Name:      "test-session",
			Workdir:   "/tmp/work",
			CreatedAt: time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC),
		},
		Status: StatusRunning,
	}

	data, err := json.Marshal(sws)
	if err != nil {
		t.Fatalf("json.Marshal(SessionWithStatus) error: %v", err)
	}

	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("json.Unmarshal error: %v", err)
	}

	// Must include all Session fields plus "status"
	wantKeys := []string{"id", "name", "workdir", "created_at", "status"}
	for _, k := range wantKeys {
		if _, ok := m[k]; !ok {
			t.Errorf("JSON missing key %q; got keys: %v", k, keys(m))
		}
	}

	// Verify status values marshal as expected strings
	statusTests := []struct {
		status Status
		want   string
	}{
		{StatusRunning, "running"},
		{StatusIdle, "idle"},
		{StatusNeedsInput, "needs_input"},
		{StatusExited, "exited"},
	}
	for _, tt := range statusTests {
		sws.Status = tt.status
		data, err := json.Marshal(sws)
		if err != nil {
			t.Fatalf("json.Marshal with status %v error: %v", tt.status, err)
		}
		var m2 map[string]any
		if err := json.Unmarshal(data, &m2); err != nil {
			t.Fatalf("json.Unmarshal error: %v", err)
		}
		got, _ := m2["status"].(string)
		if got != tt.want {
			t.Errorf("status %v marshaled as %q, want %q", tt.status, got, tt.want)
		}
	}
}

func TestStatusConstants(t *testing.T) {
	tests := []struct {
		status Status
		want   string
	}{
		{StatusRunning, "running"},
		{StatusIdle, "idle"},
		{StatusNeedsInput, "needs_input"},
		{StatusExited, "exited"},
	}
	for _, tt := range tests {
		if string(tt.status) != tt.want {
			t.Errorf("Status constant = %q, want %q", string(tt.status), tt.want)
		}
	}
}

// keys returns the keys of a map for test failure messages.
func keys(m map[string]any) []string {
	result := make([]string, 0, len(m))
	for k := range m {
		result = append(result, k)
	}
	return result
}
