# Verification

## Automated checks

Run from the repository root with Go 1.24 or later:

```sh
go test ./...
go test -race ./...
go vet ./...
go build ./...
GOOS=linux GOARCH=amd64 go build ./...
GOOS=linux GOARCH=arm64 go build ./...
```

The tests use local HTTP servers, temporary SQLite databases, generated audio, and controlled queue processors. FFmpeg integration cases are skipped when `ffmpeg` or `ffprobe` is not on `PATH`. No Spotify account or copyrighted fixture is required.

To build Linux release binaries without CGO:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o dist/spoticli-linux-amd64 ./cmd/spoticli
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o dist/spoticli-linux-arm64 ./cmd/spoticli
```

The TUI runs in an alternate-screen terminal. Basic no-credential checks can exercise home, help, invalid URLs, and clean quit; metadata resolution and live downloads require separately configured provider credentials.

Offline executable checks are in `tests/executable_smoke.py` and `tests/tui_pipeline_smoke.py`. They seed the normal SQLite metadata cache in an isolated configuration directory and use an FFmpeg-generated sine wave explicitly marked CC0 in a temporary audio manifest. The PTY scripts need `pexpect`, `pyte` and Pillow, available from `tests/requirements-smoke.txt`.

The audit regression suite also checks shared Jamendo HTTP clients, candidate ambiguity, HTTPS redirect policy, public-address dialing, DNS changes, cancellation, interrupted resume, FFmpeg failure cleanup, decoded output validation, PKCE callback state, token refresh, queue persistence and duplicate dispatch prevention.

## External checks

Offline tests cannot establish Spotify Developer Dashboard eligibility, access to a particular user's playlists, or availability of a matching Jamendo recording. Verify those against your own Spotify and Jamendo credentials using `spoticli doctor`, `spoticli info`, and a track for which you have an authorized audio source.

Spotify's documented collection page sizes differ by endpoint. The client requests 100 playlist items, 50 album tracks and 10 artist albums, then follows server-provided `next` links with same-origin validation and cycle protection.

## Latest workspace run

On December 10, 2026, the workspace ran `go test ./... -count=1`, `go test -race ./... -count=1`, `go vet ./...`, `go build ./...`, and both Python smoke scripts successfully. The CLI end-to-end smoke checked all four resource types, playlist/catalog deduplication, album/single artist filtering, MP3/AAC/ALAC codecs, output tags and provenance, collisions, unavailable-source recovery, persisted queue operations, and flag validation. The TUI PTY smoke checked selection, searching, artist release filtering, format navigation, a short terminal, queue processing and controls, help scrolling, and clean exit. Spotify/Jamendo production connectivity was not tested because provider credentials are not configured.
