# SpotiCLI implementation plan

## Architecture

`cmd/spoticli` composes a Cobra CLI and Bubble Tea application. Domain models have no infrastructure dependencies. `spotify` owns authentication, API access, pagination and catalog resolution. `audio` owns explicitly downloadable sources and FFmpeg probing/conversion. `downloader` owns execution and queue transitions. `storage` persists queue snapshots, history and expiring metadata in SQLite. Configuration uses Viper; credentials come from environment or a private PKCE token file.

## Ordered deliverables

1. Foundation: initialize Go dependencies; implement validated config, strict Spotify URL/URI parser, domain models and SQLite. Verify parser, config and recovery tests.
2. Spotify: implement PKCE login and refresh, client-credentials fallback, timeout/cancellation, bounded retries, cache, safe pagination, track/playlist/album/artist resolution and conservative recording deduplication. Verify with httptest, including 2026 playlist item fields and access-denied responses.
3. TUI: implement home, loading, preview, track/release selection, filtering, format configuration, queue and help screens. Verify navigation, input routing and terminal resizing with model tests.
4. Audio: implement Jamendo downloadable-only exact matching and licensed manifest sources; validate codecs/bitrates; probe, remux or encode through FFmpeg; preserve embedded artwork and tags; write collision-safe files and provenance metadata. Verify with generated sine-wave audio.
5. Reliability: bounded concurrent queue, persistent state transitions, pause dispatch, resume, cancellation, retry and crash recovery. Verify cancellation and persistence using real SQLite and controlled processors.
6. Release: run go test ./..., go test -race ./..., go vet ./..., go build ./...; produce Linux binaries, exercise CLI and TUI in a PTY, document installation, authorization, source configuration and limitations.

## Design decisions

## Follow-up audit and execution (2026-12-09)

1. Reproduce resume and queue edge cases with HTTP/SQLite regression tests. Validate complete byte ranges, cancellation targets, immutable snapshots and retry progress.
2. Exercise TUI format fields and selected queue details at short terminal sizes. Keep focused controls visible and prevent duplicate batch insertion while enqueue is running.
3. Run the real executable against a persisted queue and generated, licensed local audio. Cover MP3, AAC, ALAC, unavailable sources, retry and restart.
4. Run uncached tests, race detection, vet and Linux builds. Run the PTY smoke test in an isolated Python environment and record results and screenshots.

Live Spotify and Jamendo checks require credentials, which are absent in this environment. Use local HTTP fixtures for API behavior and the real FFmpeg binary for audio verification.

## Existing design decisions

- Dark terminal surfaces follow the requested developer-tool aesthetic, with readable neutral text and green reserved for focus and completion.
- A stable bordered shell and bottom key hints retain orientation across screens.
- Track rows use the terminal's own monospaced font to align names, artists and durations.
- Small terminals switch to compact rows and scroll through content; no artwork rendering protocol is assumed. Artwork is exposed as a URL and embedded when provided by the audio source.
- Motion is limited to an optional loading spinner. Energy 1, rhythm 1, motion 1.
- Progress counts terminal queue outcomes and source byte events, never a timer-based estimate.

## External references checked on 2026-12-09

- https://developer.spotify.com/personal/documentation/web-api/concepts/access-tiers
- https://developer.spotify.com/personal/documentation/web-api/references/changes/february-2026
- https://developer.spotify.com/personal/documentation/web-api/references/changes/july-2026
- https://developer.jamendo.com/v3.0/tracks

Playlist access is tier/user-dependent; current endpoints use `/items` and nested `item`, with legacy response fields accepted for compatibility. Jamendo candidates must have explicit download permission, a license URL, an exact normalized title/artist match and a compatible duration. No Spotify audio is accessed.
