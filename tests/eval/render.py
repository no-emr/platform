#!/usr/bin/env python3
"""Draw the image and PDF documents of tests/eval from each case's source.txt.

    python3 tests/eval/render.py [case ...]     # needs Pillow; macOS fonts by default

The drawn files are committed, so this is needed only after changing a
source.txt. Lines starting with ">" are drawn as handwriting; "---" is a rule;
"===" starts a new page (PDF);
~~text~~ is crossed out; %%text%% is smudged until it cannot be read.
Everything here is made up: never base a case on a real person's document.
"""
import json
import os
import random
import re
import sys
import zlib

from PIL import Image, ImageDraw, ImageFilter, ImageFont

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "cases")
PRINT_FONT = os.environ.get("EVAL_PRINT_FONT", "/System/Library/Fonts/Menlo.ttc")
HAND_FONTS = os.environ.get(
    "EVAL_HAND_FONTS",
    "/System/Library/Fonts/Supplemental/Bradley Hand Bold.ttf:/System/Library/Fonts/Noteworthy.ttc",
).split(":")
WIDTH, MARGIN = 1240, 70
MARKUP = re.compile(r"(~~.+?~~|%%.+?%%)")


def draw_line(page, x, y, text, font, ink, rng, hand):
    """Draw one line, letter by letter when handwritten"""
    for part in MARKUP.split(text):
        struck, smudged = part.startswith("~~"), part.startswith("%%")
        if struck or smudged:
            part = part[2:-2]
        start = x
        draw = ImageDraw.Draw(page)
        if hand:
            for ch in part:
                draw.text((x + rng.uniform(-1, 1), y + rng.uniform(-3, 3)), ch, font=font, fill=ink)
                x += draw.textlength(ch, font=font) + rng.uniform(-1, 1.5)
        else:
            draw.text((x, y), part, font=font, fill=ink)
            x += draw.textlength(part, font=font)
        height = font.size
        if struck:
            for dy in (0.55, 0.75):
                draw.line((start - 8, y + height * dy + rng.uniform(-5, 5), x + 8, y + height * dy + rng.uniform(-5, 5)), fill=ink, width=5)
        if smudged:
            box = (int(start) - 4, int(y) - 6, int(x) + 4, int(y + height * 1.4))
            page.paste(page.crop(box).filter(ImageFilter.GaussianBlur(13)), box)


def render(case_dir):
    with open(os.path.join(case_dir, "case.json"), encoding="utf-8") as f:
        target = json.load(f)["file"]
    source = os.path.join(case_dir, "source.txt")
    if not os.path.exists(source):
        return
    with open(source, encoding="utf-8") as f:
        sheets = [sheet.splitlines() for sheet in re.split(r"^===\n", f.read(), flags=re.M)]
    rng = random.Random(zlib.crc32(os.path.basename(case_dir).encode()))
    hand_font = ImageFont.truetype(rng.choice(HAND_FONTS), 46)
    print_font = ImageFont.truetype(PRINT_FONT, 26)
    ink = rng.choice([(25, 35, 110), (30, 30, 35)])

    pages = [draw_page(lines, hand_font, print_font, ink, rng) for lines in sheets]
    out = os.path.join(case_dir, target)
    if target.endswith(".pdf"):
        pages[0].save(out, resolution=150, save_all=True, append_images=pages[1:])
    else:
        pages[0].convert("P", palette=Image.ADAPTIVE, colors=32).save(out, optimize=True)
    print(out)


def draw_page(lines, hand_font, print_font, ink, rng):
    heights = [78 if line.startswith(">") else 44 for line in lines]
    page = Image.new("RGB", (WIDTH, sum(heights) + 2 * MARGIN), (252, 251, 246))
    y = MARGIN
    for line, height in zip(lines, heights):
        if line.strip() == "---":
            ImageDraw.Draw(page).line((MARGIN, y + 20, WIDTH - MARGIN, y + 20), fill=(90, 90, 90), width=2)
        elif line.startswith(">"):
            draw_line(page, MARGIN + rng.uniform(0, 25), y, line[1:], hand_font, ink, rng, True)
        else:
            draw_line(page, MARGIN, y, line, print_font, (20, 20, 20), rng, False)
        y += height
    if any(line.startswith(">") for line in lines):
        page = page.rotate(rng.uniform(-1.2, 1.2), expand=True, fillcolor=(252, 251, 246), resample=Image.BICUBIC)
    return page


if __name__ == "__main__":
    for name in sys.argv[1:] or sorted(os.listdir(ROOT)):
        if os.path.isdir(os.path.join(ROOT, name)):
            render(os.path.join(ROOT, name))
