# SpotiCLI

Spotify metadata manager and authorized audio downloader for Linux. Bubble Tea provides the interactive interface; Cobra commands provide JSON metadata and batch automation.

Spotify is used for **metadata only**. Audio comes from explicitly downloadable Jamendo recordings or a licensed source manifest supplied by you. A Spotify URL does not guarantee that an authorized audio source exists. Missing sources are marked `Unavailable`.

## Install

Requirements: Go 1.24+, Linux, FFmpeg and ffprobe.

```sh
# Arch Linux
sudo pacman -S go ffmpeg
make build
make install
spoticli doctor
```

The default install location is `~/.local/bin/spoticli`. Add `~/.local/bin` to PATH. `make release` produces Linux amd64 and arm64 executables plus `dist/SHA256SUMS`. These builds use pure-Go SQLite and do not require a system SQLite library.

## Spotify authorization

Create a Spotify developer application and register this exact redirect URI:

```text
http://127.0.0.1:8898/callback
```

```sh
export SPOTICLI_SPOTIFY_CLIENT_ID='your-client-id'
spoticli auth login
spoticli
```

Open the URL printed by login. Authorization uses PKCE with state validation and the `playlist-read-private` and `playlist-read-collaborative` scopes. The loopback callback waits up to five minutes. No client secret is required for this flow. Tokens are stored in a mode-0600 file inside the private configuration directory, not in config.yaml or logs. This is filesystem protection, not encryption or an OS keyring.

For catalog-only access, an optional `SPOTICLI_SPOTIFY_CLIENT_SECRET` enables client credentials. User-specific playlist access requires user authorization. `spoticli auth logout` removes the saved token.

Spotify access depends on application tier, account eligibility, allowed users, scopes and market. Current playlist endpoints use `/items`. Some playlists expose metadata but not contents. SpotiCLI reports access restrictions instead of claiming an empty playlist was successfully processed. See [Spotify integration notes](docs/spotify.md).

## Audio sources

### Jamendo

```sh
export SPOTICLI_JAMENDO_CLIENT_ID='your-jamendo-client-id'
```

The adapter accepts only tracks with `audiodownload_allowed=true`, a download URL and a Creative Commons license URL. Matching requires the normalized title and first credited artist to match, and duration within three seconds when Spotify supplies a duration. Ambiguous matches are rejected. Matching metadata is not an acoustic identity guarantee. Configure an explicit manifest mapping when exact source identity matters.

Jamendo is queried for FLAC downloads. Availability depends on the provider. Follow each recording's license and Jamendo's API terms, including attribution and non-commercial restrictions where applicable. Provider attribution and license are written to file tags and per-track JSON.

### Licensed source manifest

Use recordings you own or have permission to download. A manifest is a JSON array:

```json
[
  {
    "spotify_id": "YOUR_22_CHARACTER_TRACK_ID",
    "path": "/home/you/authorized-audio/recording.flac",
    "license": "CC0-1.0",
    "attribution": "Artist name, recording title",
    "download_allowed": true
  }
]
```

An entry may use `isrc` instead of `spotify_id`, and `url` instead of `path`. URLs must use HTTPS, including redirects. Relative paths are resolved against the manifest directory. Only explicitly allowed entries with a non-empty license are used. The manifest is your explicit mapping and permission declaration; the application cannot independently verify your rights.

Set `sources.manifest` in config.yaml to its path. Manifest matches take priority over Jamendo. See [configuration](docs/configuration.md).

## TUI

Run `spoticli`, paste a track, playlist, album or artist URL, then press Enter.

1. Preview metadata, artwork URL and deduplicated tracks.
2. Select tracks with Space, A or N; search with `/`.
3. For artists, press V to select releases and F to cycle release categories.
4. Press Enter to choose MP3 or M4A, codec, bitrate/quality and output directory.
5. Press Enter to add the batch and start the queue.

| Key | Action |
| --- | --- |
| Up/Down, Tab/Shift+Tab | Navigate rows or output fields |
| Space | Toggle selection or change an output value |
| A / N | Select / deselect visible tracks or releases |
| `/` | Search tracks; Enter applies, Esc clears while editing |
| V / F | Artist release screen / category filter |
| Left/Right | Change output option |
| P / R | Pause dispatch / resume queue |
| T | Retry failed, unavailable or cancelled items |
| X / C | Cancel selected item / all pending and active items |
| D | Remove selected inactive item |
| Ctrl+Q | Open queue from URL input |
| Esc | Back |
| `?` | Help, from empty URL input or a non-text control |
| Ctrl+C | Quit; interrupted active items return to pending |

Existing queue work starts paused when entering the TUI. Press R in the queue to resume it. Enqueuing a new batch resumes the queue. Pause allows active files to finish and prevents new dispatch. HTTP downloads can resume only when the server supports byte ranges and provides a strong ETag. Local sources restart their copy.

## Commands

```sh
spoticli info 'https://open.spotify.com/track/TRACK_ID'
spoticli tracks 'spotify:playlist:PLAYLIST_ID'
spoticli download 'spotify:track:TRACK_ID' --format mp3 --bitrate 320
spoticli download 'spotify:album:ALBUM_ID' --format mp3 --bitrate 256
spoticli download 'spotify:playlist:PLAYLIST_ID' --format m4a --codec aac
spoticli download 'spotify:artist:ARTIST_ID' --filter albums --format m4a
spoticli download 'spotify:album:ALBUM_ID' --format m4a --codec alac
spoticli download 'spotify:album:ALBUM_ID' --format m4a --quality source
spoticli queue
spoticli queue --resume
spoticli queue --retry
spoticli queue --cancel all
spoticli queue --remove ITEM_ID
spoticli config --init
spoticli doctor
```

Replace the uppercase IDs with real 22-character Spotify IDs. `info` and `tracks` emit JSON. Download accepts `--select ID1,ID2`, `--output DIRECTORY` and `--concurrency 1..8`. Download and queue-resume commands process persisted pending work as well as newly added items. They return a nonzero exit code when failed, unavailable or cancelled items remain. Only one application instance may use a configuration directory at a time.

## Formats and files

- MP3: 128, 192, 256 or 320 kbps, default 320.
- M4A: AAC or ALAC. High-quality AAC defaults to a 256 kbps encoding target. This is a target, not a claim about source fidelity.
- M4A source quality remuxes existing AAC/ALAC without audio re-encoding and rejects incompatible codecs. It cannot turn MP3 into source-quality M4A.
- Compatible audio is copied without re-encoding. Tags are updated through FFmpeg; embedded source artwork is retained when supported by the output container.
- Converting lossy audio to another codec, a higher bitrate or ALAC does not restore lost quality.

Output defaults to `~/Music/SpotiCLI/{Tracks,Playlists,Albums,Artists}`. Batches get resource folders, numbered files, resource metadata.json and per-track provenance JSON. Filenames are sanitized, collisions get numeric suffixes, and final audio publication is atomic on the output filesystem. `overwrite: false` is the default.

## Verification and architecture

```sh
go test ./...
go test -race ./...
go vet ./...
go build ./...
```

Tests use httptest servers, real temporary SQLite databases and generated sine-wave audio. FFmpeg integration tests skip when FFmpeg is unavailable. They do not download copyrighted recordings or require API credentials.

For executable end-to-end checks using cached Spotify-shaped fixtures and generated CC0 audio, run `python3 tests/executable_smoke.py`. For terminal interaction checks, install `pexpect`, `pyte` and `Pillow` from `tests/requirements-smoke.txt`, then run `python3 tests/tui_smoke.py` and `python3 tests/tui_pipeline_smoke.py`. These scripts use a temporary config directory and make no live API calls.

See [architecture](docs/architecture.md), [configuration](docs/configuration.md), [authorized audio sources](docs/audio-sources.md), [troubleshooting](docs/troubleshooting.md), [Spotify access](docs/spotify.md), and [verification evidence](docs/verification.md).

## Limitations

Live Spotify login and Jamendo downloads require your credentials and have not been verified against a personal account in this workspace. Catalog coverage and playlist access are limited by Spotify; downloadable audio coverage is limited by authorized providers. Deduplication prefers ISRC and otherwise uses title, credited artists and close duration, so it is conservative rather than acoustic fingerprinting. Spotify artwork is exposed as metadata/URL; the application does not render image protocols or fetch Spotify artwork into third-party audio. Existing embedded source artwork is preserved when compatible. Conversion reports its actual stage; it does not invent a per-second encoding percentage. Queue progress counts terminal outcomes, including unavailable/cancelled items, and download byte progress is reported separately.
