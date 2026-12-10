"""Run the real CLI with cached fixture metadata and generated audio. No live API calls."""

import json
import tempfile

from smoke_fixture import ALBUM, ARTIST, PLAYLIST, SECOND, TRACK, Fixture


with tempfile.TemporaryDirectory(prefix="spoticli-executable-") as directory:
    f = Fixture(directory)
    f.run("doctor")
    assert json.loads(f.run("info", f"spotify:track:{TRACK}"))["name"] == "Generated Tone"
    assert len(json.loads(f.run("tracks", f"spotify:playlist:{PLAYLIST}"))) == 2
    catalog = json.loads(f.run("info", f"spotify:artist:{ARTIST}"))
    assert len(catalog["releases"]) == 2 and len(catalog["tracks"]) == 2
    assert len(json.loads(f.run("tracks", f"spotify:artist:{ARTIST}", "--filter", "singles"))) == 1

    f.run("download", f"spotify:track:{TRACK}", "--format", "mp3", "--bitrate", "128")
    f.validate_output(f.queue()[-1], "mp3")
    original = f.queue()[-1]["output"]
    f.run("download", f"spotify:track:{TRACK}", "--format", "mp3", "--bitrate", "128")
    assert f.queue()[-1]["output"] != original

    f.run("download", f"spotify:album:{ALBUM}", "--format", "m4a", "--codec", "aac", succeeds=False)
    assert f.queue()[-1]["status"] == "Unavailable"
    f.entries.append(f.entry(SECOND))
    f.save_manifest()
    f.run("queue", "--retry")
    for item in f.queue()[-2:]:
        assert item["status"] == "Completed"
        f.validate_output(item, "aac")

    f.run("download", f"spotify:artist:{ARTIST}", "--format", "m4a", "--codec", "alac")
    for item in f.queue()[-2:]:
        f.validate_output(item, "alac")
    f.run("download", f"spotify:playlist:{PLAYLIST}", "--select", TRACK, "--format", "mp3", "--bitrate", "256")
    f.validate_output(f.queue()[-1], "mp3")
    f.run("queue", "--cancel", "unknown", succeeds=False)
    f.run("queue", "--remove", f.queue()[-1]["id"])
    f.run("download", f"spotify:track:{TRACK}", "--concurrency", "0", succeeds=False)
    assert all(item["status"] == "Completed" for item in f.queue())

print("PASS: real CLI metadata for all resources, deduplication, artist filter, MP3/AAC/ALAC files,")
print("      tags/provenance, collision handling, unavailable/retry, persisted queue, remove, flag errors")
