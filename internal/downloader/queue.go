package downloader

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/rizi/spoticli/internal/audio"
	"github.com/rizi/spoticli/internal/models"
)

type Status string

const (
	Pending     Status = "Pending"
	Processing  Status = "Processing"
	Completed   Status = "Completed"
	Failed      Status = "Failed"
	Cancelled   Status = "Cancelled"
	Unavailable Status = "Unavailable"
)

type Item struct {
	ID           string                  `json:"id"`
	BatchID      string                  `json:"batch_id"`
	Track        models.Track            `json:"track"`
	Resource     models.ResourceRef      `json:"resource"`
	ResourceName string                  `json:"resource_name"`
	Directory    string                  `json:"directory"`
	Options      audio.ConversionOptions `json:"options"`
	Overwrite    bool                    `json:"overwrite"`
	Position     int                     `json:"position"`
	Status       Status                  `json:"status"`
	Stage        string                  `json:"stage,omitempty"`
	Received     int64                   `json:"received,omitempty"`
	TotalBytes   int64                   `json:"total_bytes,omitempty"`
	Output       string                  `json:"output,omitempty"`
	Error        string                  `json:"error,omitempty"`
	Attempts     int                     `json:"attempts"`
}
type Event struct {
	Stage    string
	Received int64
	Total    int64
}
type Processor interface {
	Process(context.Context, Item, func(Event)) (string, error)
}
type QueueStore interface {
	Save(context.Context, string, any) error
	Delete(context.Context, string) error
	Load(context.Context) ([][]byte, error)
}
type Queue struct {
	mu          sync.Mutex
	store       QueueStore
	processor   Processor
	items       []*Item
	concurrency int
	paused      bool
	started     bool
	ctx         context.Context
	cancel      context.CancelFunc
	active      map[string]context.CancelFunc
	wg          sync.WaitGroup
	lastError   error
}

func NewQueue(store QueueStore, p Processor, concurrency int) (*Queue, error) {
	if concurrency < 1 || concurrency > 8 {
		return nil, fmt.Errorf("concurrency must be between 1 and 8")
	}
	q := &Queue{store: store, processor: p, concurrency: concurrency, active: map[string]context.CancelFunc{}}
	rows, err := store.Load(context.Background())
	if err != nil {
		return nil, err
	}
	for _, b := range rows {
		var item Item
		if err := json.Unmarshal(b, &item); err != nil {
			return nil, fmt.Errorf("corrupt queue item: %w", err)
		}
		if item.Status == Processing {
			item.Status = Pending
			item.Stage = "Recovered after interruption"
			if err := store.Save(context.Background(), item.ID, item); err != nil {
				return nil, err
			}
		}
		q.items = append(q.items, &item)
	}
	return q, nil
}
func (q *Queue) Add(items []Item) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	ids := map[string]bool{}
	for _, i := range q.items {
		ids[i.ID] = true
	}
	for _, item := range items {
		if item.ID == "" || ids[item.ID] {
			return fmt.Errorf("queue item ID is empty or duplicated")
		}
		ids[item.ID] = true
	}
	for _, item := range items {
		item.Status = Pending
		item.Error = ""
		if err := q.store.Save(context.Background(), item.ID, item); err != nil {
			return err
		}
		copy := cloneItem(item)
		q.items = append(q.items, &copy)
	}
	return nil
}
func (q *Queue) Start(ctx context.Context) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.started {
		return
	}
	q.started = true
	q.ctx, q.cancel = context.WithCancel(ctx)
	for i := 0; i < q.concurrency; i++ {
		q.wg.Add(1)
		go q.worker()
	}
}
func (q *Queue) Close() {
	q.mu.Lock()
	if q.cancel != nil {
		q.cancel()
	}
	q.mu.Unlock()
	q.wg.Wait()
}
func (q *Queue) Pause()       { q.mu.Lock(); defer q.mu.Unlock(); q.paused = true }
func (q *Queue) Resume()      { q.mu.Lock(); defer q.mu.Unlock(); q.paused = false }
func (q *Queue) Paused() bool { q.mu.Lock(); defer q.mu.Unlock(); return q.paused }
func (q *Queue) Error() error { q.mu.Lock(); defer q.mu.Unlock(); return q.lastError }
func (q *Queue) Snapshot() []Item {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]Item, len(q.items))
	for i, item := range q.items {
		out[i] = cloneItem(*item)
	}
	return out
}

func cloneItem(item Item) Item {
	item.Track.Artists = slices.Clone(item.Track.Artists)
	item.Track.ReleaseIDs = slices.Clone(item.Track.ReleaseIDs)
	item.Options.Metadata = maps.Clone(item.Options.Metadata)
	return item
}
func (q *Queue) persist(item *Item) {
	if err := q.store.Save(context.Background(), item.ID, item); err != nil {
		q.lastError = fmt.Errorf("persist queue: %w", err)
		q.paused = true
	}
}
func (q *Queue) Cancel(id string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	found := id == ""
	for _, i := range q.items {
		if id != "" && id != i.ID {
			continue
		}
		found = true
		if i.Status == Pending || i.Status == Processing {
			i.Status = Cancelled
			i.Stage = "Cancelled"
			q.persist(i)
			if cancel := q.active[i.ID]; cancel != nil {
				cancel()
			}
		}
	}
	if !found {
		return fmt.Errorf("queue item not found: %s", id)
	}
	return q.lastError
}
func (q *Queue) Remove(id string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	for n, i := range q.items {
		if i.ID != id {
			continue
		}
		if _, ok := q.active[id]; ok {
			return fmt.Errorf("cancel item and wait for the active worker before removing it")
		}
		if err := q.store.Delete(context.Background(), id); err != nil {
			return err
		}
		q.items = append(q.items[:n], q.items[n+1:]...)
		return nil
	}
	return fmt.Errorf("queue item not found")
}
func (q *Queue) Retry() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, i := range q.items {
		if _, ok := q.active[i.ID]; ok {
			continue
		}
		if i.Status == Failed || i.Status == Unavailable || i.Status == Cancelled {
			i.Status = Pending
			i.Error = ""
			i.Received = 0
			i.TotalBytes = 0
			i.Stage = "Waiting to retry"
			q.persist(i)
		}
	}
	return q.lastError
}
func (q *Queue) Idle() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, i := range q.items {
		if i.Status == Pending || i.Status == Processing {
			return false
		}
	}
	return len(q.active) == 0
}
func (q *Queue) next() (*Item, Item, context.Context, context.CancelFunc) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.paused || q.ctx.Err() != nil {
		return nil, Item{}, nil, nil
	}
	for _, i := range q.items {
		if i.Status != Pending {
			continue
		}
		i.Status = Processing
		i.Stage = "Finding authorized audio"
		i.Attempts++
		q.persist(i)
		if q.lastError != nil {
			i.Status = Pending
			return nil, Item{}, nil, nil
		}
		ctx, cancel := context.WithCancel(q.ctx)
		q.active[i.ID] = cancel
		return i, cloneItem(*i), ctx, cancel
	}
	return nil, Item{}, nil, nil
}
func terminal(s Status) bool {
	return s == Completed || s == Failed || s == Cancelled || s == Unavailable
}
func NewBatch(r models.Resource, tracks []models.Track, directory string, o audio.ConversionOptions, overwrite bool) []Item {
	batch := fmt.Sprintf("%d", time.Now().UnixNano())
	out := make([]Item, 0, len(tracks))
	for n, t := range tracks {
		out = append(out, Item{ID: fmt.Sprintf("%s-%d", batch, n+1), BatchID: batch, Track: t, Resource: r.Ref, ResourceName: r.Name, Directory: directory, Options: o, Overwrite: overwrite, Position: n + 1, Status: Pending})
	}
	return out
}
