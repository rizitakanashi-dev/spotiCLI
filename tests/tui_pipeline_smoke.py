"""Exercise the actual TUI from cached metadata through real audio output."""

import tempfile
import time

import pexpect
import pyte

from smoke_fixture import ALBUM, ARTIST, PLAYLIST, SECOND, TRACK, BINARY, Fixture


screen = pyte.Screen(90, 30)
stream = pyte.Stream(screen)


def drain(child, seconds=0.3):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        try:
            data = child.read_nonblocking(65536, timeout=0.05)
            if "\x1b]11;?" in data:
                child.send("\x1b]11;rgb:1515/1818/1e1e\x1b\\")
            if "\x1b[6n" in data:
                child.send("\x1b[1;1R")
            stream.feed(data)
        except pexpect.TIMEOUT:
            pass


def expect(text):
    actual = "\n".join(screen.display)
    assert text in actual, f"Missing {text!r}:\n{actual}"


def send(child, keys):
    child.send(keys)
    drain(child)


def wait_for(child, text):
    for _ in range(40):
        drain(child, 0.2)
        if text in "\n".join(screen.display):
            return
    expect(text)


with tempfile.TemporaryDirectory(prefix="spoticli-tui-pipeline-") as directory:
    f = Fixture(directory)
    f.entries.append(f.entry(SECOND))
    f.save_manifest()
    child = pexpect.spawn(str(BINARY), ["--config-dir", str(f.config)], env=f.env,
                          dimensions=(30, 90), encoding="utf-8", timeout=8)
    try:
        drain(child, 1)
        expect("Spotify URL")
        send(child, f"spotify:album:{ALBUM}\r")
        wait_for(child, "Generated Album")
        send(child, "n")
        expect("0 selected")
        send(child, " ")
        expect("1 selected")
        send(child, "/")
        send(child, "Second")
        send(child, "\r")
        expect("Second Tone")
        send(child, " ")
        expect("2 selected")
        send(child, "/")
        send(child, "\x1b")
        send(child, "\r")
        expect("OUTPUT CONFIGURATION")
        send(child, "\x1b[C")
        expect("Format: M4A")
        child.setwinsize(18, 90)
        screen.resize(lines=18, columns=90)
        drain(child)
        for _ in range(5):
            send(child, "\t")
        expect("Output directory:")
        send(child, "\r")
        wait_for(child, "QUEUE / Finished")
        expect("Completed 2")
        child.setwinsize(30, 90)
        screen.resize(lines=30, columns=90)
        drain(child)
        send(child, "P")
        expect("Paused")
        send(child, "R")
        expect("Finished")
        send(child, "\x1b")
        send(child, "\x15" + f"spotify:artist:{ARTIST}\r")
        wait_for(child, "SpotiCLI Tests")
        send(child, "v")
        expect("ARTIST RELEASES")
        send(child, "n")
        send(child, "f")
        expect("Filter: Albums")
        send(child, "a")
        send(child, "\r")
        expect("2 selected")
        send(child, "\r")
        expect("OUTPUT CONFIGURATION")
        send(child, "\x1b[C")
        expect("Format: MP3")
        send(child, "\r")
        wait_for(child, "Completed 4")
        send(child, "d")
        expect("Processed 3 / 3")
        send(child, "\x1b")
        send(child, "\x15")
        send(child, "?")
        expect("KEYBOARD")
        child.setwinsize(18, 90)
        screen.resize(lines=18, columns=90)
        drain(child)
        for _ in range(25):
            child.send("\x1b[B")
        drain(child)
        expect("Pause lets active files finish")
        send(child, "\x1b")
        child.send("\x03")
        child.expect(pexpect.EOF)
        child.close()
        assert child.exitstatus == 0, child.exitstatus
    finally:
        if child.isalive():
            child.terminate(force=True)
    queue = f.queue()
    assert len(queue) == 3 and all(i["status"] == "Completed" for i in queue)
    for item in queue:
        f.validate_output(item, item["options"]["codec"])

print("PASS: TUI album lookup, deselect/toggle/search, M4A format, focused directory at 90x18,")
print("      real queue completion, pause/resume, artist release filter/selection, MP3 batch,")
print("      remove, scrollable help, clean quit, persisted files/tags/provenance")
