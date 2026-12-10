package downloader

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/rizi/spoticli/internal/audio"
)

func (q *Queue) worker() {
	defer q.wg.Done()
	ticker := time.NewTicker(75 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-q.ctx.Done():
			return
		default:
		}
		item, copy, ctx, cancel := q.next()
		if item == nil {
			select {
			case <-q.ctx.Done():
				return
			case <-ticker.C:
			}
			continue
		}
		path, err := q.processor.Process(ctx, copy, func(e Event) {
			q.mu.Lock()
			defer q.mu.Unlock()
			if item.Status != Processing {
				return
			}
			item.Stage = e.Stage
			item.Received = e.Received
			item.TotalBytes = e.Total
		})
		cancel()
		q.mu.Lock()
		delete(q.active, item.ID)
		if item.Status == Cancelled {
			item.Stage = "Cancelled"
		} else if q.ctx.Err() != nil && errors.Is(err, context.Canceled) {
			item.Status = Pending
			item.Stage = "Interrupted; ready to resume"
		} else if errors.Is(err, audio.ErrUnavailable) {
			item.Status = Unavailable
			item.Error = err.Error()
			item.Stage = "Unavailable"
		} else if err != nil {
			item.Status = Failed
			item.Error = err.Error()
			item.Stage = "Failed"
			slog.Error("queue item failed", "id", item.ID, "track", item.Track.Name, "error", err)
		} else {
			item.Status = Completed
			item.Output = path
			item.Error = ""
			item.Stage = "Completed"
		}
		q.persist(item)
		q.mu.Unlock()
	}
}
