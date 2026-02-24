package notify

import (
	"sync"
	"testing"
)

func TestSetTokenAndGetToken(t *testing.T) {
	store := NewTokenStore()

	store.SetToken("human", "fcm-token-abc")

	tok, ok := store.GetToken("human")
	if !ok {
		t.Fatal("expected token to exist")
	}
	if tok != "fcm-token-abc" {
		t.Errorf("token = %q, want %q", tok, "fcm-token-abc")
	}
}

func TestGetToken_NotFound(t *testing.T) {
	store := NewTokenStore()

	_, ok := store.GetToken("nonexistent")
	if ok {
		t.Error("expected token to not exist")
	}
}

func TestTokenReplacement(t *testing.T) {
	store := NewTokenStore()

	store.SetToken("human", "old-token")
	store.SetToken("human", "new-token")

	tok, ok := store.GetToken("human")
	if !ok {
		t.Fatal("expected token to exist")
	}
	if tok != "new-token" {
		t.Errorf("token = %q, want %q (should be replaced)", tok, "new-token")
	}
}

func TestDeleteToken(t *testing.T) {
	store := NewTokenStore()

	store.SetToken("human", "token-to-delete")
	store.DeleteToken("human")

	_, ok := store.GetToken("human")
	if ok {
		t.Error("expected token to be deleted")
	}
}

func TestDeleteToken_NonExistent(t *testing.T) {
	store := NewTokenStore()

	// Should not panic.
	store.DeleteToken("nonexistent")
}

func TestGetAllTokens(t *testing.T) {
	store := NewTokenStore()

	store.SetToken("human", "token-human")
	store.SetToken("openclaw", "token-openclaw")

	all := store.GetAllTokens()

	if len(all) != 2 {
		t.Fatalf("GetAllTokens count = %d, want 2", len(all))
	}
	if all["human"] != "token-human" {
		t.Errorf("human token = %q, want %q", all["human"], "token-human")
	}
	if all["openclaw"] != "token-openclaw" {
		t.Errorf("openclaw token = %q, want %q", all["openclaw"], "token-openclaw")
	}

	// Verify returned map is a copy: modifying it doesn't affect the store.
	all["human"] = "modified"
	tok, _ := store.GetToken("human")
	if tok != "token-human" {
		t.Errorf("store token = %q, want %q (returned map should be a copy)", tok, "token-human")
	}
}

func TestGetAllTokens_Empty(t *testing.T) {
	store := NewTokenStore()

	all := store.GetAllTokens()
	if len(all) != 0 {
		t.Errorf("GetAllTokens count = %d, want 0", len(all))
	}
}

func TestTokenStore_ConcurrentAccess(t *testing.T) {
	store := NewTokenStore()
	var wg sync.WaitGroup

	// 10 goroutines setting/getting/deleting simultaneously.
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			key := "principal-" + string(rune('A'+id))
			for j := 0; j < 100; j++ {
				store.SetToken(key, "token-val")
				store.GetToken(key)
				store.GetAllTokens()
				store.DeleteToken(key)
			}
		}(i)
	}

	wg.Wait()
}
