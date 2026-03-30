package snippets

import (
	"testing"
	"time"
)

func TestCreateAndGet(t *testing.T) {
	store := NewStore(100, 1<<20)

	sn, err := store.Create("test", "hello world", time.Hour)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := store.Get(sn.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	if got.Content != "hello world" {
		t.Errorf("expected 'hello world', got %q", got.Content)
	}
	if got.Label != "test" {
		t.Errorf("expected label 'test', got %q", got.Label)
	}
}

func TestListOmitsContent(t *testing.T) {
	store := NewStore(100, 1<<20)

	store.Create("one", "content1", time.Hour)
	store.Create("two", "content2", time.Hour)

	list := store.List()
	if len(list) != 2 {
		t.Fatalf("expected 2 snippets, got %d", len(list))
	}

	for _, sn := range list {
		if sn.Content != "" {
			t.Errorf("List should not include content, got %q", sn.Content)
		}
	}
}

func TestDelete(t *testing.T) {
	store := NewStore(100, 1<<20)

	sn, _ := store.Create("del", "to delete", time.Hour)
	err := store.Delete(sn.ID)
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}

	_, err = store.Get(sn.ID)
	if err == nil {
		t.Error("expected error after delete")
	}
}

func TestMaxSize(t *testing.T) {
	store := NewStore(100, 5) // max 5 bytes

	_, err := store.Create("big", "123456", time.Hour)
	if err == nil {
		t.Error("expected error for oversized content")
	}
}

func TestMaxCount(t *testing.T) {
	store := NewStore(2, 1<<20)

	store.Create("one", "a", time.Hour)
	store.Create("two", "b", time.Hour)

	_, err := store.Create("three", "c", time.Hour)
	if err == nil {
		t.Error("expected error when limit reached")
	}
}

func TestGetNotFound(t *testing.T) {
	store := NewStore(100, 1<<20)

	_, err := store.Get("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent ID")
	}
}

func TestDefaultTTL(t *testing.T) {
	store := NewStore(100, 1<<20)

	sn, err := store.Create("test", "content", 0) // 0 TTL = default
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Should default to 24h
	expected := time.Now().Add(24 * time.Hour)
	diff := sn.ExpiresAt.Sub(expected)
	if diff > time.Minute || diff < -time.Minute {
		t.Errorf("expected ~24h TTL, got expiry %v (diff: %v)", sn.ExpiresAt, diff)
	}
}
