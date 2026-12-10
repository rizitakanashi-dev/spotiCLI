# Spotify integration and access

Documentation checked on December 9, 2026:

- [Access tiers](https://developer.spotify.com/personal/documentation/web-api/concepts/access-tiers)
- [February 2026 changes](https://developer.spotify.com/personal/documentation/web-api/references/changes/february-2026)
- [July 2026 changes](https://developer.spotify.com/personal/documentation/web-api/references/changes/july-2026)
- [Jamendo track download permissions](https://developer.jamendo.com/v3.0/tracks)

Spotify documents Personal and Business access with different eligibility, permitted users, endpoints and quotas. Check the tier shown in your Developer Dashboard. Personal eligibility can require Premium and a restricted user list. This application does not assume an endpoint is available merely because a URL parses successfully.

## Endpoints

| Resource | Requests |
| --- | --- |
| Track | GET /v1/tracks/{id} |
| Playlist | GET /v1/playlists/{id}, GET /v1/playlists/{id}/items |
| Album | GET /v1/albums/{id}, GET /v1/albums/{id}/tracks |
| Artist | GET /v1/artists/{id}, GET /v1/artists/{id}/albums, album requests for each release |

The 2026 playlist schema renamed tracks to items and nested track to item. The client supports the current and legacy response wrappers. Playlist contents can be restricted to the authorized user's accessible playlists. A metadata-only response produces an explanatory access error.

Artist release filters map to album, single and compilation include_groups. The implementation does not use removed top-tracks or several-tracks endpoints. Catalog availability is market-dependent, and aggregation is limited to what Spotify returns to your application.

## Authorization

PKCE uses a local HTTP loopback redirect at 127.0.0.1:8898, a random verifier, S256 challenge and random OAuth state. The application requests playlist-read-private and playlist-read-collaborative. Refresh tokens are stored in the private token file and refreshed as needed. Optional client credentials may retrieve catalog metadata but cannot substitute for user authorization where required.

401 suggests reauthorization. 403 explains access/tier/user/scope restrictions. 404 explains resource, endpoint or market unavailability. 429 respects Retry-After within a bounded retry budget; account quota exhaustion returns immediately so automation does not hammer the API.

Live authorization and production endpoint behavior must be verified with your own application credentials. Offline tests cover documented response shapes, pagination, retries and access failures, but do not establish that a given account has production access.
