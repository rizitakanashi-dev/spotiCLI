package downloader

import (
	"context"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rizi/spoticli/internal/audio"
	"github.com/rizi/spoticli/internal/models"
	"github.com/rizi/spoticli/internal/storage"
)

type processorFunc func(context.Context, Item, func(Event)) (string, error)

func (f processorFunc) Process(c context.Context, i Item, e func(Event)) (string, error) {
	return f(c, i, e)
}
func wait(t *testing.T, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if f() {
			return
		}
		time.Sleep(time.Millisecond * 5)
	}
	t.Fatal("queue did not reach expected state")
}
func TestQueuePauseRetryPersistence(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "q.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var attempts atomic.Int32
	p := processorFunc(func(ctx context.Context, i Item, emit func(Event)) (string, error) {
		if attempts.Add(1) == 1 {
			return "", fmt.Errorf("temporary source failure")
		}
		return "/real/output.mp3", nil
	})
	q, err := NewQueue(st, p, 2)
	if err != nil {
		t.Fatal(err)
	}
	q.Pause()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q.Start(ctx)
	defer q.Close()
	if err := q.Add([]Item{{ID: "a", Status: Pending}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if attempts.Load() != 0 {
		t.Fatal("dispatched while paused")
	}
	q.Resume()
	wait(t, func() bool { return q.Snapshot()[0].Status == Failed })
	if err := q.Retry(); err != nil {
		t.Fatal(err)
	}
	wait(t, func() bool { return q.Snapshot()[0].Status == Completed })
	recovered, err := NewQueue(st, p, 1)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Snapshot()[0].Status != Completed {
		t.Fatal("lost completed item")
	}
}
func TestQueueCancelAndRecoverProcessing(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "q.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Save(context.Background(), "a", Item{ID: "a", Status: Processing}); err != nil {
		t.Fatal(err)
	}
	p := processorFunc(func(ctx context.Context, i Item, emit func(Event)) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	})
	q, err := NewQueue(st, p, 1)
	if err != nil {
		t.Fatal(err)
	}
	if q.Snapshot()[0].Status != Pending {
		t.Fatal("interrupted item not recovered")
	}
	q.Start(context.Background())
	defer q.Close()
	wait(t, func() bool { return q.Snapshot()[0].Status == Processing })
	if err := q.Cancel("a"); err != nil {
		t.Fatal(err)
	}
	wait(t, func() bool { return q.Snapshot()[0].Status == Cancelled })
}

func TestQueueCancelUnknownItem(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "q.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	q, err := NewQueue(st, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Cancel("nonexistent"); err == nil {
		t.Fatal("cancelling unknown item should report the missing ID")
	}
}

func TestQueueRetryClearsPreviousProgress(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "q.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Save(context.Background(), "a", Item{ID: "a", Status: Failed, Received: 100, TotalBytes: 200}); err != nil {
		t.Fatal(err)
	}
	q, err := NewQueue(st, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Retry(); err != nil {
		t.Fatal(err)
	}
	i := q.Snapshot()[0]
	if i.Received != 0 || i.TotalBytes != 0 {
		t.Fatalf("stale progress after retry: %+v", i)
	}
}

func TestQueueSnapshotDoesNotExposeMutableTrackData(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "q.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	q, err := NewQueue(st, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	item := Item{ID: "a", Track: models.Track{Artists: []string{"Original"}, ReleaseIDs: []string{"album"}}, Options: audio.ConversionOptions{Metadata: map[string]string{"title": "Original"}}}
	if err := q.Add([]Item{item}); err != nil {
		t.Fatal(err)
	}
	item.Track.Artists[0] = "Modified by caller"
	snapshot := q.Snapshot()
	if snapshot[0].Track.Artists[0] != "Original" {
		t.Fatal("Add retained mutable caller data")
	}
	snapshot[0].Track.Artists[0] = "Modified snapshot"
	snapshot[0].Track.ReleaseIDs[0] = "other"
	snapshot[0].Options.Metadata["title"] = "Modified snapshot"
	current := q.Snapshot()[0]
	if current.Track.Artists[0] != "Original" || current.Track.ReleaseIDs[0] != "album" || current.Options.Metadata["title"] != "Original" {
		t.Fatalf("snapshot changed live queue data: %+v", current)
	}
}

func TestQueuePreventsDuplicateDispatchDuringCancellation(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "q.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	started := make(chan struct{})
	cancelled := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	p := processorFunc(func(ctx context.Context, _ Item, _ func(Event)) (string, error) {
		calls.Add(1)
		close(started)
		<-ctx.Done()
		close(cancelled)
		<-release
		return "", ctx.Err()
	})
	q, err := NewQueue(st, p, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Add([]Item{{ID: "same"}}); err != nil {
		t.Fatal(err)
	}
	if err := q.Add([]Item{{ID: "same"}}); err == nil {
		t.Fatal("duplicate job ID accepted")
	}
	q.Start(context.Background())
	q.Start(context.Background())
	defer q.Close()
	defer close(release)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("processor not started")
	}
	if err := q.Cancel("same"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("cancel did not reach processor")
	}
	if err := q.Retry(); err != nil {
		t.Fatal(err)
	}
	if q.Snapshot()[0].Status != Cancelled || calls.Load() != 1 {
		t.Fatal("retried an active cancelled worker")
	}
	if err := q.Remove("same"); err == nil {
		t.Fatal("removed a still-active worker")
	}
}
