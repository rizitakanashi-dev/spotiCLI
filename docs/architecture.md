# Architecture

## Dependency flow

```text
cmd/spoticli
  internal/cli       Cobra commands, composition, logging, instance lock
  internal/tui       Bubble Tea state machine and keyboard routing
    spotify          metadata resolution and OAuth
    downloader       persistent queue and concurrent workers
      audio          licensed sources, ffprobe, FFmpeg
    storage          SQLite queue, history, expiring cache
    config           Viper defaults, overrides and validation
    models           shared resource/track types and deduplication
    parser           strict Spotify URL/URI parsing
```

Spotify and audio acquisition are separate interfaces. Spotify responses are never used as audio streams. AudioSource exposes Search and Download; AudioConverter exposes Convert with context cancellation and validated options. The queue accepts a Processor and QueueStore, so tests can exercise real persistence while controlling external work.

## Metadata

The client resolves track, playlist, album and artist references. Collection endpoints follow next-page links with an origin check, cycle detection and a page limit. Playlist decoding accepts both current item and legacy track wrappers, skips local/removed/non-track entries, and retains reported totals separately from available deduplicated tracks.

Artist aggregation visits each release once, obtains its tracks and deduplicates recordings. ISRC takes precedence; the fallback compares normalized title, credited artists and duration within two seconds. Release membership survives deduplication so a recording remains selectable through any release that contains it. Different non-empty ISRCs are retained.

HTTP calls use request timeouts and context cancellation. 429/5xx responses receive at most three retries with exponential backoff or Retry-After, capped at a two-minute wait. QUOTA_EXCEEDED returns immediately. Spotify redirects are restricted to the configured API origin. Collection requests use the documented endpoint limits (playlist 100, album tracks 50, artist releases 10) and validate pagination origin and cycles. Authentication supports PKCE user authorization, refresh and optional client credentials. Successful JSON is cached for fifteen minutes.

## Audio and files

Manifest sources explicitly map Spotify IDs or ISRCs to authorized local files or HTTPS downloads. Jamendo requires explicit download permission and license metadata. Source selection filters invalid candidates and refuses multiple valid candidates instead of choosing the first. The pipeline downloads bytes, probes actual media, chooses stream-copy/remux/encode, applies supported tags, validates codec/container and decodes the output, fsyncs the encoded file and publishes it atomically.

With overwrite disabled, publication uses a hard link on the same filesystem and retries collision suffixes. A per-job checksum receipt makes a retry idempotent after an interruption between file publication and queue persistence. HTTP resume validates the full Content-Range and ETag, verifies all requested bytes arrived, and restarts stale partials after an unsatisfiable range. Each output has provenance JSON containing the source, license, attribution, Spotify metadata and conversion options. A resource metadata.json captures the fetched batch. Embedded source artwork is mapped when present; unsupported artwork/container combinations can fail with FFmpeg's error rather than silently producing an invalid file. AAC is only stream-copied when its bitrate matches the selected target; otherwise the requested encoding is performed.

## Queue

Transitions are Pending → Processing → Completed, Failed or Unavailable. Cancellation marks pending/active work Cancelled and cancels active contexts. Retry returns Failed/Unavailable/Cancelled items to Pending. Pause blocks dispatch while active work drains. On shutdown, interrupted processing returns to Pending; crash recovery converts persisted Processing items to Pending.

Worker count is bounded between one and eight. Queue updates are serialized by a mutex and persisted to SQLite. Progress events update actual stage and bytes in memory; durable status changes are saved. Retry clears stale byte progress, unknown cancellation IDs return an error, and snapshots deep-copy mutable track/options data. A filesystem lock prevents two processes from consuming the same configuration queue. Queue insertion order is preserved across completion updates.

## TUI

Screens: home, loading, resource preview, artist releases, output configuration and queue. Input fields own text keys while focused; screen shortcuts apply outside text editing. Stale cancelled metadata results are ignored through generation IDs. Rows scroll with keyboard navigation; the help view is scrollable and compact queue layouts keep the selected item and its error visible in short terminals. Batch submission is locked until persistence finishes. Long strings are sanitized against terminal control characters and clipped by display width.

Aggregate progress measures settled queue outcomes, not estimated elapsed work. Download bytes come from actual reads. Encoding exposes its stage without an invented percentage. Small terminal layouts are compact, with a resize message below 24×12.
