package downloader

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

func Sanitize(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, s)
	s = strings.Trim(s, " .")
	for len(s) > 160 {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	if s == "" || s == "." || s == ".." {
		return "Untitled"
	}
	return s
}
func publish(tmp, dest string, overwrite bool) (string, error) {
	return publishTracked(tmp, dest, overwrite, func(string) error { return nil })
}
func publishTracked(tmp, dest string, overwrite bool, before func(string) error) (string, error) {
	if overwrite {
		if err := before(dest); err != nil {
			return "", err
		}
		if err := os.Rename(tmp, dest); err != nil {
			return "", err
		}
		return dest, nil
	}
	ext := filepath.Ext(dest)
	stem := strings.TrimSuffix(dest, ext)
	for n := 1; n < 10000; n++ {
		path := dest
		if n > 1 {
			path = fmt.Sprintf("%s (%d)%s", stem, n, ext)
		}
		if err := before(path); err != nil {
			return "", err
		}
		if err := os.Link(tmp, path); err == nil {
			if err := os.Remove(tmp); err != nil {
				return "", err
			}
			return path, nil
		} else if !os.IsExist(err) {
			return "", err
		}
	}
	return "", fmt.Errorf("too many filename collisions")
}
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".metadata-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	_, err = publish(f.Name(), path, false)
	return err
}
func OutputFolder(item Item) string {
	category := "Tracks"
	switch item.Resource.Kind {
	case "playlist":
		category = "Playlists"
	case "album":
		category = "Albums"
	case "artist":
		category = "Artists"
	}
	base := filepath.Join(item.Directory, category)
	if item.Resource.Kind != "track" {
		base = filepath.Join(base, Sanitize(item.ResourceName))
	}
	return base
}
