# Configuration

Run `spoticli config --init` to create `~/.config/spoticli/config.yaml`. Existing files are never replaced by this command. `spoticli config` shows effective settings. Use `--config-dir PATH` for a separate configuration and queue.

```yaml
download:
  directory: ~/Music/SpotiCLI
  format: mp3
  mp3_bitrate: 320
  m4a_codec: aac
  m4a_quality: high
  m4a_bitrate: 256
  overwrite: false
  concurrency: 3
ui:
  theme: dark
  animations: true
  show_progress: true
spotify:
  market: ID
  playlist_api: items
sources:
  jamendo: true
  manifest: ""
```

MP3 bitrates: 128, 192, 256, 320. M4A codecs: aac, alac. M4A qualities: source, high, custom. AAC encoding bitrates: 64 through 320 kbps. Source-quality and ALAC conversions do not accept a bitrate override. Source-quality M4A preserves the input AAC or ALAC codec. Concurrency is limited to 1 through 8 workers; Spotify catalog requests are sequential and independent of download concurrency.

`ui.animations: false` disables the spinner. `ui.show_progress: false` hides the aggregate bar while retaining status/count information. Only the dark theme is implemented.

`spotify.playlist_api: tracks` is an explicit compatibility option for applications that still expose the older endpoint. The default follows the 2026 `/items` API. This does not grant access to restricted playlists.

`sources.manifest` points to a JSON file of authorized source mappings. See README for its schema. `sources.jamendo: false` disables Jamendo lookup. With neither a matching manifest nor a configured Jamendo client ID, tracks become Unavailable.

Viper accepts environment overrides using uppercase names and underscores, for example `SPOTICLI_DOWNLOAD_CONCURRENCY=2` or `SPOTICLI_DOWNLOAD_DIRECTORY=/srv/music`.

Credentials use these dedicated environment variables:

- `SPOTICLI_SPOTIFY_CLIENT_ID`
- `SPOTICLI_SPOTIFY_CLIENT_SECRET` (optional, catalog client credentials)
- `SPOTICLI_JAMENDO_CLIENT_ID`

`.env.example` is a template; SpotiCLI does not automatically load .env files. Export values in your shell or use your environment manager.

Configuration storage contains `config.yaml`, `cache/`, `logs/spoticli.log`, `spoticli.db`, `instance.lock` and, after login, `tokens.json`. Metadata cache entries are persisted in SQLite with a fifteen-minute TTL and token-specific namespaces. Queue state and recent resource activity also live in SQLite. The config directory is created with mode 0700, and database/token/log files with mode 0600. Token files are plaintext protected by filesystem permissions, not encrypted.

HTTP partial downloads live under the output resource's `.spoticli-work/` directory. A strong ETag and byte-range response are required to append safely. Failed/cancelled partial work remains available for retry; successful work directories are removed.
