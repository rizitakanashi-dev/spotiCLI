package spotify

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/rizi/spoticli/internal/models"
)

func (c *Client) playlist(ctx context.Context, r *models.Resource) error {
	var p struct {
		Name   string  `json:"name"`
		Images []image `json:"images"`
		Owner  struct {
			Name string `json:"display_name"`
			ID   string `json:"id"`
		} `json:"owner"`
		Items *struct {
			Total int `json:"total"`
		} `json:"items"`
		Tracks *struct {
			Total int `json:"total"`
		} `json:"tracks"`
	}
	if err := c.get(ctx, "playlists/"+r.Ref.ID, &p); err != nil {
		return err
	}
	r.Name = p.Name
	r.Owner = p.Owner.Name
	if r.Owner == "" {
		r.Owner = p.Owner.ID
	}
	r.Artwork = art(p.Images)
	if p.Items != nil {
		r.Total = p.Items.Total
	} else if p.Tracks != nil {
		r.Total = p.Tracks.Total
	} else {
		r.Warning = "Spotify returned playlist metadata without contents; your app tier or user may not have access"
		return fmt.Errorf("%s", r.Warning)
	}
	items, err := c.pages(ctx, c.endpoint("playlists/"+r.Ref.ID+"/"+c.PlaylistAPI))
	if err != nil {
		return err
	}
	skipped := 0
	for _, b := range items {
		var item struct {
			Item  *apiTrack `json:"item"`
			Track *apiTrack `json:"track"`
			Local bool      `json:"is_local"`
		}
		if err := json.Unmarshal(b, &item); err != nil {
			return err
		}
		t := item.Item
		if t == nil {
			t = item.Track
		}
		if t == nil || item.Local || t.Local || t.ID == "" || (t.Type != "" && t.Type != "track") {
			skipped++
			continue
		}
		r.Tracks = append(r.Tracks, t.model())
	}
	r.Tracks = models.Deduplicate(r.Tracks)
	if skipped > 0 {
		r.Warning = fmt.Sprintf("Skipped %d local, removed or non-track items", skipped)
	}
	return nil
}
