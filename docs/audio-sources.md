# Authorized audio sources

SpotiCLI uses Spotify only to resolve metadata. The downloader accepts a recording only when the source declares download permission and a non-empty license.

## Licensed manifest

The manifest is the safest way to select an exact recording. Use one `spotify_id` or `isrc` mapping per track when the identity matters. A matching manifest entry takes priority over Jamendo. Multiple valid entries for the same track are rejected as ambiguous instead of choosing the first entry.

Local `path` entries are copied from regular files. Remote `url` entries must use HTTPS. Remote downloads reject credentials in URLs, HTTP downgrade redirects, redirect chains to private, loopback, link-local, multicast, reserved or localhost destinations, and DNS answers that include a non-public address. The built-in transport resolves and validates addresses immediately before dialing. A custom HTTP transport or proxy can still route traffic according to its own policy, so this is defense in depth rather than a complete SSRF guarantee.

Each downloaded source is written to a private working directory. Strong ETags and byte ranges are required before a partial HTTP file is appended. A changed entity, incomplete range, interrupted response or cancellation leaves resumable work when safe. Successful publication removes temporary work. Output files are probed and decoded with FFmpeg before queue completion.

## Jamendo

Jamendo search requires a client ID and accepts only results with `audiodownload_allowed=true`, a Creative Commons license URL, an HTTPS download URL, matching normalized title and artist, and duration within three seconds when Spotify supplies a duration. More than one matching Jamendo recording is an error. Search and download use the same configured HTTP client, including its transport, TLS settings, proxy and test-server behavior. Search has a 30-second request deadline; downloads use the client timeout, with a 30-minute default.

Jamendo matching metadata is not acoustic fingerprinting. Verify the recording and license yourself and preserve the generated attribution and provenance JSON.

## Unavailable and ambiguous sources

`Unavailable` means no valid authorized candidate was returned. `ambiguous authorized audio sources` means more than one valid candidate was returned, so the job stops without downloading. Remove the duplicate mapping or provide one explicit manifest entry. Invalid candidates are ignored; a valid candidate is never selected merely because it appeared first among invalid data.
