package models

import "testing"

func TestDedupPreservesDifferentRecordings(t *testing.T) {
	tracks := []Track{{ID: "a", Name: "Song", Artists: []string{"Artist"}, ISRC: "US0000000001", DurationMS: 180000}, {ID: "b", Name: "Song", Artists: []string{"Artist"}, ISRC: "US0000000001", DurationMS: 180000}, {ID: "c", Name: "Song", Artists: []string{"Artist"}, ISRC: "US0000000002", DurationMS: 180000}, {ID: "d", Name: "Song (Live)", Artists: []string{"Artist"}, DurationMS: 180000}}
	if got := Deduplicate(tracks); len(got) != 3 {
		t.Fatalf("got %d", len(got))
	}
}

func TestDedupRetainsReleaseMembership(t *testing.T) {
	tracks := []Track{{ID: "a", AlbumID: "standard", Name: "Song", ISRC: "recording"}, {ID: "b", AlbumID: "deluxe", Name: "Song", ISRC: "recording"}}
	got := Deduplicate(tracks)
	if len(got) != 1 || len(got[0].ReleaseIDs) != 2 {
		t.Fatalf("release membership lost: %+v", got)
	}
}

func TestDedupRetainsNewlyDiscoveredISRC(t *testing.T) {
	tracks := []Track{
		{ID: "a", Name: "Song", Artists: []string{"Artist"}, DurationMS: 180000},
		{ID: "b", Name: "Song", Artists: []string{"Artist"}, DurationMS: 180000, ISRC: "US0000000001"},
		{ID: "c", Name: "Song", Artists: []string{"Artist"}, DurationMS: 180000, ISRC: "US0000000002"},
	}
	got := Deduplicate(tracks)
	if len(got) != 2 || got[0].ISRC != "US0000000001" {
		t.Fatalf("distinct recording merged or ISRC lost: %+v", got)
	}
}
