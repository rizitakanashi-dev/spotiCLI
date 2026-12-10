package storage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCacheExpiryQueueAndHistoryPersistence(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "spoticli.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.PutCache(ctx, "expired", []byte("old"), -time.Second); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.GetCache(ctx, "expired"); ok {
		t.Fatal("expired value returned")
	}
	if err = s.PutCache(ctx, "fresh", []byte("new"), time.Minute); err != nil {
		t.Fatal(err)
	}
	if err = s.Save(ctx, "id", map[string]string{"status": "Pending"}); err != nil {
		t.Fatal(err)
	}
	if err = s.Record(ctx, "Real title", "album"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	b, ok := s.GetCache(ctx, "fresh")
	if !ok || string(b) != "new" {
		t.Fatal("cache lost")
	}
	rows, err := s.Load(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("queue lost: %v %v", rows, err)
	}
	activity, err := s.Recent(ctx)
	if err != nil || len(activity) != 1 || activity[0].Title != "Real title" {
		t.Fatalf("history lost %v %v", activity, err)
	}
	if err = s.Delete(ctx, "id"); err != nil {
		t.Fatal(err)
	}
	rows, _ = s.Load(ctx)
	if len(rows) != 0 {
		t.Fatal("queue delete failed")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("database permissions", info, err)
	}
}

func TestQueueOrderSurvivesOutOfOrderUpdates(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	for _, id := range []string{"one", "two", "one"} {
		if err = s.Save(ctx, id, map[string]string{"id": id}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var first struct {
		ID string `json:"id"`
	}
	json.Unmarshal(rows[0], &first)
	if first.ID != "one" {
		t.Fatal("queue order changed when worker completed", first.ID)
	}
}
