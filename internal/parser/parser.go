package parser

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/rizi/spoticli/internal/models"
)

var idPattern = regexp.MustCompile(`^[A-Za-z0-9]{22}$`)
var localePattern = regexp.MustCompile(`^intl-[a-z]{2}(?:-[A-Za-z]{2})?$`)

func Parse(input string) (models.ResourceRef, error) {
	input = strings.TrimSpace(input)
	var kind, id string
	if strings.HasPrefix(input, "spotify:") {
		parts := strings.Split(input, ":")
		if len(parts) != 3 {
			return models.ResourceRef{}, fmt.Errorf("invalid Spotify URI")
		}
		kind, id = parts[1], parts[2]
	} else {
		u, err := url.Parse(input)
		if err != nil || u.Scheme != "https" || u.Host != "open.spotify.com" || u.User != nil || u.Fragment != "" {
			return models.ResourceRef{}, fmt.Errorf("use an https://open.spotify.com URL or spotify: URI")
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) == 3 && localePattern.MatchString(parts[0]) {
			parts = parts[1:]
		}
		if len(parts) != 2 {
			return models.ResourceRef{}, fmt.Errorf("expected resource type and Spotify ID")
		}
		kind, id = parts[0], parts[1]
	}
	switch kind {
	case "track", "playlist", "album", "artist":
	default:
		return models.ResourceRef{}, fmt.Errorf("unsupported Spotify resource %q", kind)
	}
	if !idPattern.MatchString(id) {
		return models.ResourceRef{}, fmt.Errorf("Spotify ID must contain 22 alphanumeric characters")
	}
	return models.ResourceRef{Kind: kind, ID: id}, nil
}
