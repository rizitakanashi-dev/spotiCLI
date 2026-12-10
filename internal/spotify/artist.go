package spotify

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/rizi/spoticli/internal/models"
)

func (c *Client) artist(ctx context.Context, r *models.Resource, filter string) error {
	group := "album,single,compilation"
	switch filter {
	case "", "all":
	case "albums":
		group = "album"
	case "singles":
		group = "single"
	case "compilations":
		group = "compilation"
	default:
		return fmt.Errorf("artist filter must be all, albums, singles or compilations")
	}
	var a struct {
		Name   string  `json:"name"`
		Images []image `json:"images"`
	}
	if err := c.get(ctx, "artists/"+r.Ref.ID, &a); err != nil {
		return err
	}
	r.Name = a.Name
	r.Artists = []string{a.Name}
	r.Artwork = art(a.Images)
	items, err := c.pages(ctx, c.endpoint("artists/"+r.Ref.ID+"/albums")+"&include_groups="+group)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, b := range items {
		var album apiAlbum
		if err := json.Unmarshal(b, &album); err != nil {
			return err
		}
		if seen[album.ID] {
			continue
		}
		seen[album.ID] = true
		if filter == "albums" && album.Type != "album" || filter == "singles" && album.Type != "single" || filter == "compilations" && album.Type != "compilation" {
			continue
		}
		release := models.Resource{Ref: models.ResourceRef{Kind: "album", ID: album.ID}}
		if err := c.album(ctx, &release); err != nil {
			return fmt.Errorf("artist release %s: %w", album.Name, err)
		}
		r.Releases = append(r.Releases, models.Release{ID: album.ID, Name: album.Name, Type: album.Type, Date: album.Date})
		r.Tracks = append(r.Tracks, release.Tracks...)
	}
	r.Tracks = models.Deduplicate(r.Tracks)
	r.Total = len(r.Tracks)
	return nil
}
