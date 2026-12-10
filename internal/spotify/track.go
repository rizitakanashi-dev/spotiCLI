package spotify

import (
	"context"
	"github.com/rizi/spoticli/internal/models"
)

func (c *Client) track(ctx context.Context, r *models.Resource) error {
	var t apiTrack
	if err := c.get(ctx, "tracks/"+r.Ref.ID+"?market="+c.Market, &t); err != nil {
		return err
	}
	r.Name = t.Name
	r.Artists = names(t.Artists)
	r.Artwork = art(t.Album.Images)
	r.ReleaseDate = t.Album.Date
	r.Total = 1
	r.Tracks = []models.Track{t.model()}
	return nil
}
