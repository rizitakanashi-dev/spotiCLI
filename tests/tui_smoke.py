"""Exercise the built TUI in a PTY and capture its rendered terminal cells.

Run with pexpect, pyte and Pillow installed. No API credentials are needed.
"""

import os
from pathlib import Path
import tempfile
import time

import pexpect
import pyte
from PIL import Image, ImageDraw, ImageFont


ROOT = Path(__file__).resolve().parents[1]
screen = pyte.Screen(90, 30)
stream = pyte.Stream(screen)
env = dict(os.environ, TERM="xterm-256color", COLORTERM="truecolor")
env.pop("SPOTICLI_SPOTIFY_CLIENT_ID", None)
env.pop("SPOTICLI_SPOTIFY_CLIENT_SECRET", None)


def drain(child, seconds=0.5):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        try:
            data=child.read_nonblocking(65536, timeout=0.05)
            if "\x1b]11;?" in data:
                child.send("\x1b]11;rgb:1515/1818/1e1e\x1b\\")
            if "\x1b[6n" in data:
                child.send("\x1b[1;1R")
            stream.feed(data)
        except pexpect.TIMEOUT:
            pass


def expect_text(text):
    actual = "\n".join(screen.display)
    assert text in actual, f"Missing {text!r}:\n{actual}"


def capture():
    target = ROOT / "docs" / "screenshots"
    target.mkdir(parents=True, exist_ok=True)
    (target / "home.txt").write_text("\n".join(screen.display) + "\n")
    font = ImageFont.truetype("/usr/share/fonts/TTF/DejaVuSansMono.ttf", 16)
    cell_w, cell_h, padding = 10, 21, 18
    image = Image.new("RGB", (90 * cell_w + padding * 2, 30 * cell_h + padding * 2), "#15181e")
    draw = ImageDraw.Draw(image)
    for y in range(30):
        for x in range(90):
            cell = screen.buffer[y][x]
            color = cell.fg
            if len(color) == 6 and all(c in "0123456789abcdef" for c in color.lower()):
                color = "#" + color
            else:
                color = {"green": "#8bd5a0", "white": "#e5e7eb", "brightblack": "#b4b8c2"}.get(color, "#e5e7eb")
            draw.text((padding + x * cell_w, padding + y * cell_h), cell.data, font=font, fill=color)
    image.save(target / "home.png")


with tempfile.TemporaryDirectory(prefix="spoticli-smoke-") as config_dir:
    child = pexpect.spawn(str(ROOT / "bin" / "spoticli"), ["--config-dir", config_dir],
                          env=env, dimensions=(30, 90), encoding="utf-8", timeout=5)
    try:
        drain(child, 1)
        expect_text("Spotify URL")
        expect_text("No recent activity")
        capture()
        child.send("?")
        drain(child)
        expect_text("KEYBOARD")
        child.send("\x1b")
        drain(child)
        expect_text("Spotify URL")
        child.send("\x11")
        drain(child)
        expect_text("No queued tracks")
        child.send("\x1b")
        drain(child)
        child.send("invalid\r")
        drain(child)
        expect_text("Error:")
        child.send("\x15")
        child.send("https://open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC\r")
        drain(child, 1)
        expect_text("SPOTICLI_SPOTIFY_CLIENT_ID")
        child.setwinsize(24, 40)
        drain(child)
        expect_text("SpotiCLI")
        child.send("\x03")
        child.expect(pexpect.EOF)
        child.close()
        assert child.exitstatus == 0, child.exitstatus
    finally:
        if child.isalive():
            child.terminate(force=True)

print("PASS: home, help/back, empty queue/back, invalid input, missing credentials, resize, clean quit")
print("Captured docs/screenshots/home.png from actual PTY-rendered cells")
