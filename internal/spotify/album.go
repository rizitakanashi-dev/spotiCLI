package spotify

import (
	"context"
	"encoding/json"
	"github.com/rizi/spoticli/internal/models"
)

func (c *Client) album(ctx context.Context, r *models.Resource) error {
	var a apiAlbum
	if err := c.get(ctx, "albums/"+r.Ref.ID+"?market="+c.Market, &a); err != nil {
		return err
	}
	r.Name = a.Name
	r.Artists = names(a.Artists)
	r.ReleaseDate = a.Date
	r.Artwork = art(a.Images)
	r.Total = a.Total
	items, err := c.pages(ctx, c.endpoint("albums/"+r.Ref.ID+"/tracks"))
	if err != nil {
		return err
	}
	for _, b := range items {
		var t apiTrack
		if err := json.Unmarshal(b, &t); err != nil {
			return err
		}
		t.Album = a
		r.Tracks = append(r.Tracks, t.model())
	}
	r.Tracks = models.Deduplicate(r.Tracks)
	return nil
}
