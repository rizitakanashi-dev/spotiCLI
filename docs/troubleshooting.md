# Troubleshooting

## FFmpeg is missing

Run `spoticli doctor`. Install both `ffmpeg` and `ffprobe` using the distribution package. Source-quality M4A, AAC/ALAC conversion, metadata updates and decoded-output validation require FFmpeg. The application reports an actionable error and does not mark a corrupt or unvalidated file as completed.

## A download is unavailable

Spotify metadata does not imply an audio download. Configure an authorized manifest entry or set `SPOTICLI_JAMENDO_CLIENT_ID`. Check that the source has explicit download permission, a license, a supported codec and an HTTPS URL.

## A download is ambiguous

SpotiCLI intentionally stops when multiple valid manifest or Jamendo recordings match. This avoids silently downloading the wrong recording. Keep one exact manifest mapping for the track or remove the competing entries.

## A download is rejected as unsafe

Remote audio must remain on HTTPS and resolve to public addresses. Redirects to HTTP, localhost, loopback, private, link-local, multicast or reserved destinations are rejected. This protects the default network path from common SSRF mistakes. It cannot prove that a custom proxy or custom transport will not route traffic internally.

## Queue recovery and retry

The queue is persisted in SQLite. Processing items are returned to `Pending` after a process interruption. Failed, unavailable and cancelled items can be retried with `spoticli queue --retry`. After publication, a checksum receipt lets a retry reuse the exact output rather than create a collision file. If the output was changed or deleted, SpotiCLI processes the job again.

Partial HTTP files remain under the resource `.spoticli-work` directory only when a safe resume is possible. Local copies restart their copy, and failed conversion outputs are cleaned up when they are not resumable.

## Spotify access errors

`401` means the token expired or is invalid. `403` can indicate application tier, permitted-user, scope or playlist ownership restrictions. `404` can indicate market or endpoint availability. `429` is retried within a bounded delay unless Spotify reports account quota exhaustion. Live access still requires a configured Spotify application and eligible account.
