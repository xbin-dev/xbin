#!/usr/bin/env python3
"""Regenerate the gallery's WebP stills and silent MP4 fallback loops.

Run from any directory with Pillow, moderngl, EGL (Mesa) and FFmpeg with
libx264 installed. These are authoring tools only. The site has no build step.
"""

import argparse
import math
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

import moderngl
from PIL import Image

SITE = Path(__file__).resolve().parents[1] / "website"
SCENES = ("cascade", "orbit", "helix")
FPS = 24
SECONDS = 14
FRAME = (1920, 1440)
POSTER = (1664, 1248)


def setup():
    context = moderngl.create_standalone_context(backend="egl")
    # Read the two template literals directly. No second copy of the shader.
    _, vertex, _, fragment, _ = (SITE / "js/glass.js").read_text().split("`")
    program = context.program(vertex_shader=vertex, fragment_shader=fragment)
    triangle = context.vertex_array(program, [])
    # Match the browser's noise texture, including its initial seed.
    noise = bytearray()
    state = 7
    for _ in range(512 * 512):
        state = (1664525 * state + 1013904223) & 0xFFFFFFFF
        noise.append(state >> 24)
    grain = context.texture((512, 512), 1, bytes(noise))
    grain.build_mipmaps()
    grain.use()
    program["pointer"].value = (0.0, 0.0)
    return context, program, triangle, grain


def encode(destination, read_frame):
    count = FPS * SECONDS
    with TemporaryDirectory(dir=destination.parent) as tmp:
        movie = Path(tmp) / destination.name
        command = [
            "ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "rawvideo",
            "-video_size", f"{FRAME[0]}x{FRAME[1]}", "-pix_fmt", "rgb24",
            "-framerate", str(FPS), "-i", "-", "-an", "-vf",
            "vflip,scale=1024:768:flags=bicubic+accurate_rnd,format=yuv420p",
            "-c:v", "libx264", "-preset", "slow", "-b:v", "548k",
            "-maxrate", "655k", "-bufsize", "780k", "-movflags", "+faststart",
            str(movie),
        ]
        with subprocess.Popen(command, stdin=subprocess.PIPE) as pipe:
            for i in range(count):
                pipe.stdin.write(read_frame(i / count))
            pipe.stdin.close()
            if pipe.wait():
                raise RuntimeError(f"Could not encode {movie.name}")
        if movie.stat().st_size > 1024 * 1024:
            raise ValueError(f"{movie.name} exceeds 1 MiB")
        movie.replace(destination)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--scene", choices=SCENES, help="regenerate only this scene")
    parser.add_argument("--stills", action="store_true", help="skip the video loops")
    args = parser.parse_args()
    context, program, triangle, grain = setup()
    large = context.simple_framebuffer(tuple(2 * n for n in POSTER))
    small = context.simple_framebuffer(FRAME)

    def render(target, fraction):
        target.use()
        program["size"].value = target.size
        program["time"].value = math.tau * fraction
        triangle.render(vertices=3)
        return target.read(components=3)

    for index, name in enumerate(SCENES):
        if args.scene and name != args.scene:
            continue
        print(f"Rendering {name}", flush=True)
        program["scene"].value = index
        pixels = render(large, 0)
        still = Image.frombytes("RGB", large.size, pixels).transpose(Image.Transpose.FLIP_TOP_BOTTOM)
        still = still.resize(POSTER, Image.Resampling.LANCZOS)
        still.save(SITE / f"img/{name}.webp", quality=88, method=6)
        if not args.stills:
            encode(SITE / f"img/{name}.mp4", lambda t: render(small, t))
    grain.release()


if __name__ == "__main__":
    main()
