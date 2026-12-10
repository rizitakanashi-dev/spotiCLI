"""Offline metadata and generated CC0 audio for executable smoke tests."""

import hashlib
import json
import os
from pathlib import Path
import sqlite3
import subprocess
import time


ROOT = Path(__file__).resolve().parents[1]
BINARY = ROOT / "bin" / "spoticli"
TRACK = "1" * 22
SECOND = "2" * 22
ALBUM = "3" * 22
PLAYLIST = "4" * 22
ARTIST = "5" * 22
SINGLE = "6" * 22
TOKEN = "offline-smoke-token"


class Fixture:
    def __init__(self, directory):
        self.home = Path(directory)
        self.config = self.home / "config"
        self.output = self.home / "music"
        self.config.mkdir(mode=0o700)
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("SPOTICLI_")}
        self.env.update(SPOTICLI_SPOTIFY_CLIENT_ID="offline-smoke-client",
                        TERM="xterm-256color", COLORTERM="truecolor",
                        HTTPS_PROXY="http://127.0.0.1:1", HTTP_PROXY="http://127.0.0.1:1")
        self.manifest = self.home / "sources.json"
        self.tone = self.home / "generated.wav"
        subprocess.run(["ffmpeg", "-v", "error", "-f", "lavfi", "-i",
                        "sine=frequency=660:duration=0.6", str(self.tone)], check=True)
        self.entries = [self.entry(TRACK)]
        self.save_manifest()
        (self.config / "config.yaml").write_text(
            "sources:\n  jamendo: false\n  manifest: " + json.dumps(str(self.manifest)) +
            "\ndownload:\n  directory: " + json.dumps(str(self.output)) + "\n")
        self.run("queue")
        token_file = self.config / "tokens.json"
        token_file.write_text(json.dumps({"access_token": TOKEN, "token_type": "Bearer",
                                         "expiry": "2099-01-01T00:00:00Z"}))
        token_file.chmod(0o600)
        artist = [{"name": "SpotiCLI Tests"}]
        album = {"id": ALBUM, "name": "Generated Album", "album_type": "album",
                 "release_date": "2026-01-01", "total_tracks": 2, "artists": artist}
        single = {"id": SINGLE, "name": "Generated Single", "album_type": "single",
                  "release_date": "2026-02-01", "total_tracks": 1, "artists": artist}
        first = {"id": TRACK, "type": "track", "name": "Generated Tone", "artists": artist,
                 "album": album, "duration_ms": 600, "track_number": 1, "disc_number": 1}
        second = dict(first, id=SECOND, name="Second Tone", track_number=2)
        self.cache(f"tracks/{TRACK}?market=ID", first)
        self.cache(f"playlists/{PLAYLIST}", {"name": "Generated Playlist",
                   "owner": {"display_name": "SpotiCLI Tests"}, "items": {"total": 3}})
        self.cache(f"playlists/{PLAYLIST}/items?limit=100&market=ID",
                   {"items": [{"item": first}, {"item": second}, {"item": first}], "next": None})
        self.cache(f"albums/{ALBUM}?market=ID", album)
        self.cache(f"albums/{ALBUM}/tracks?limit=50&market=ID",
                   {"items": [first, second], "next": None})
        self.cache(f"albums/{SINGLE}?market=ID", single)
        self.cache(f"albums/{SINGLE}/tracks?limit=50&market=ID",
                   {"items": [dict(first, album=single)], "next": None})
        self.cache(f"artists/{ARTIST}", {"name": "SpotiCLI Tests"})
        for group, releases in [("album,single,compilation", [album, single]),
                                ("album", [album]), ("single", [single]), ("compilation", [])]:
            self.cache(f"artists/{ARTIST}/albums?limit=10&market=ID&include_groups={group}",
                       {"items": releases, "next": None})

    def entry(self, track):
        return {"spotify_id": track, "path": str(self.tone), "license": "CC0-1.0",
                "attribution": "Generated sine wave, SpotiCLI Tests", "download_allowed": True}

    def save_manifest(self):
        self.manifest.write_text(json.dumps(self.entries))

    def cache(self, endpoint, data):
        key = hashlib.sha256(TOKEN.encode()).hexdigest()[:16] + ":https://api.spotify.com/v1/" + endpoint
        with sqlite3.connect(self.config / "spoticli.db") as db:
            db.execute("INSERT OR REPLACE INTO cache VALUES (?,?,?)",
                       (key, json.dumps(data).encode(), int(time.time()) + 3600))

    def run(self, *args, succeeds=True):
        result = subprocess.run([str(BINARY), "--config-dir", str(self.config), *args],
                                env=self.env, capture_output=True, text=True, timeout=30)
        if (result.returncode == 0) != succeeds:
            raise AssertionError(f"{args}: exit {result.returncode}\n{result.stdout}\n{result.stderr}")
        return result.stdout

    def queue(self):
        return json.loads(self.run("queue")) or []

    def validate_output(self, item, codec):
        path = Path(item["output"])
        assert path.is_file(), item
        result = subprocess.run(["ffprobe", "-v", "error", "-show_streams", "-show_format",
                                 "-of", "json", str(path)], capture_output=True, text=True, check=True)
        media = json.loads(result.stdout)
        assert next(s for s in media["streams"] if s["codec_type"] == "audio")["codec_name"] == codec
        assert media["format"]["tags"]["title"] == item["track"]["name"]
        provenance = json.loads(Path(str(path) + ".json").read_text())
        assert provenance["source"]["license"] == "CC0-1.0"
        assert provenance["source"]["provider"] == "manifest"
