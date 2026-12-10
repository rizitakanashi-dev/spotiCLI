package models

import (
	"strings"
	"unicode"
)

type ResourceRef struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}
type Track struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Artists     []string `json:"artists"`
	Album       string   `json:"album"`
	AlbumID     string   `json:"album_id"`
	ReleaseIDs  []string `json:"release_ids,omitempty"`
	ReleaseDate string   `json:"release_date"`
	DurationMS  int      `json:"duration_ms"`
	Number      int      `json:"track_number"`
	Disc        int      `json:"disc_number"`
	ISRC        string   `json:"isrc,omitempty"`
	Artwork     string   `json:"artwork,omitempty"`
}
type Release struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	Date string `json:"date"`
}
type Resource struct {
	Ref         ResourceRef `json:"ref"`
	Name        string      `json:"name"`
	Owner       string      `json:"owner,omitempty"`
	Artists     []string    `json:"artists,omitempty"`
	ReleaseDate string      `json:"release_date,omitempty"`
	Artwork     string      `json:"artwork,omitempty"`
	Total       int         `json:"total"`
	Tracks      []Track     `json:"tracks"`
	Releases    []Release   `json:"releases,omitempty"`
	Warning     string      `json:"warning,omitempty"`
}

func Normalize(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }), " ")
}

// ISRC identifies a recording across releases. Without it, keep distinct versions
// unless title, credited artists and duration agree closely.
func Deduplicate(tracks []Track) []Track {
	out := make([]Track, 0, len(tracks))
	ids := map[string]int{}
	isrcs := map[string]int{}
	groups := map[string][]int{}
	for _, t := range tracks {
		if t.ID == "" {
			continue
		}
		t.ReleaseIDs = appendUnique(t.ReleaseIDs, t.AlbumID)
		if i, ok := ids[t.ID]; ok {
			out[i].ReleaseIDs = appendUnique(out[i].ReleaseIDs, t.ReleaseIDs...)
			if out[i].ISRC == "" && t.ISRC != "" {
				out[i].ISRC = t.ISRC
				isrcs[strings.ToUpper(t.ISRC)] = i
			}
			continue
		}
		if i, ok := isrcs[strings.ToUpper(t.ISRC)]; t.ISRC != "" && ok {
			out[i].ReleaseIDs = appendUnique(out[i].ReleaseIDs, t.ReleaseIDs...)
			ids[t.ID] = i
			continue
		}
		key := Normalize(t.Name) + "|" + Normalize(strings.Join(t.Artists, " "))
		duplicate := false
		for _, i := range groups[key] {
			prev := out[i]
			d := prev.DurationMS - t.DurationMS
			if d < 0 {
				d = -d
			}
			if (t.ISRC == "" || prev.ISRC == "") && t.DurationMS > 0 && prev.DurationMS > 0 && d <= 2000 {
				out[i].ReleaseIDs = appendUnique(out[i].ReleaseIDs, t.ReleaseIDs...)
				ids[t.ID] = i
				if t.ISRC != "" {
					out[i].ISRC = t.ISRC
					isrcs[strings.ToUpper(t.ISRC)] = i
				}
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		groups[key] = append(groups[key], len(out))
		ids[t.ID] = len(out)
		out = append(out, t)
		if t.ISRC != "" {
			isrcs[strings.ToUpper(t.ISRC)] = len(out) - 1
		}
	}
	return out
}

func appendUnique(dst []string, values ...string) []string {
	for _, v := range values {
		if v == "" {
			continue
		}
		found := false
		for _, old := range dst {
			if old == v {
				found = true
				break
			}
		}
		if !found {
			dst = append(dst, v)
		}
	}
	return dst
}

func (t Track) InReleases(selected map[string]bool) bool {
	if selected[t.AlbumID] {
		return true
	}
	for _, id := range t.ReleaseIDs {
		if selected[id] {
			return true
		}
	}
	return false
}
