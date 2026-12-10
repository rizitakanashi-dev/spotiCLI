package downloader

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/rizi/spoticli/internal/audio"
	"github.com/rizi/spoticli/internal/models"
)

type provenance struct {
	Track   models.Track            `json:"track"`
	Source  audio.AudioCandidate    `json:"source"`
	Options audio.ConversionOptions `json:"options"`
	Output  string                  `json:"output"`
}

type publication struct {
	Job        string     `json:"job"`
	Digest     string     `json:"sha256"`
	Provenance provenance `json:"provenance"`
}

func jobKey(item Item) string {
	b, _ := json.Marshal(struct {
		ID        string
		Track     models.Track
		Resource  models.ResourceRef
		Options   audio.ConversionOptions
		Position  int
		Overwrite bool
	}{item.ID, item.Track, item.Resource, item.Options, item.Position, item.Overwrite})
	hash := sha256.Sum256(b)
	return hex.EncodeToString(hash[:])
}

func fileDigest(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hash := sha256.New()
	buf := make([]byte, 128*1024)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := f.Read(buf)
		hash.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func receiptPath(item Item) string {
	hash := sha256.Sum256([]byte(item.ID))
	return filepath.Join(OutputFolder(item), ".spoticli-receipts", hex.EncodeToString(hash[:12])+".json")
}

func recoverPublication(ctx context.Context, item Item) (string, error) {
	b, err := os.ReadFile(receiptPath(item))
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var receipt publication
	if err := json.Unmarshal(b, &receipt); err != nil {
		return "", fmt.Errorf("invalid publication receipt: %w", err)
	}
	if receipt.Job != jobKey(item) {
		return "", nil
	}
	path := receipt.Provenance.Output
	if filepath.Dir(path) != filepath.Clean(OutputFolder(item)) {
		return "", fmt.Errorf("publication receipt points outside output folder")
	}
	digest, err := fileDigest(ctx, path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	// An existing collision or an externally replaced file is not this job's completed output.
	if digest != receipt.Digest {
		return "", nil
	}
	if err := audio.ValidateOutput(ctx, path, item.Options); err != nil {
		return "", err
	}
	if err := writeJSONAtomic(path+".json", receipt.Provenance); err != nil {
		return "", fmt.Errorf("restore provenance: %w", err)
	}
	return path, nil
}

func writeJSONAtomic(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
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
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(path))
}

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
