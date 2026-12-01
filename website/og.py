"""Draws 1200x630 Open Graph cards for Huncrow in obsidian & brand amber (#F2A93B).

Prefers Source Han Sans (cached in website/.cache/fonts and SHA-256 verified)
and gracefully falls back to local system CJK/Latin fonts when offline.
"""

from __future__ import annotations

import hashlib
import re
import tempfile
import urllib.error
import urllib.request
from pathlib import Path

from PIL import Image, ImageDraw, ImageFilter, ImageFont

W, H = 1200, 630
S = 2  # draw at 2x then downsample for crisp edges

FONT_COMMIT = "a4f7cf94edfb9d7ffbdfc4841de276358bd7e0f2"  # 2.005R
FONT_SHA256 = {
    "SourceHanSansCN-Bold.otf": "62383707c086a32f3afd5e293f34c7eff64c7fea31f579fdc6cbe34d920519a6",
    "SourceHanSansCN-Regular.otf": "e2bc8a2e7f37474b774fff8db758681ece40bb6947a90d571bce9dd60671a8e4",
    "SourceHanSansTW-Bold.otf": "a586990078d8fe4e97202e38fa3c2e0a61ce54009affdd9e2cfe59351ad3f5c7",
    "SourceHanSansTW-Regular.otf": "5034bc32aa64bc93ce673fe05752724bb31fc6757c6bc1d23e925052c54fd2ac",
}
CACHE = Path(__file__).resolve().parent / ".cache" / "fonts"

# Huncrow dark tokens (internal/theme/theme.go)
BG_TOP = (20, 21, 23)      # #141517
BG_BOT = (15, 16, 18)      # #0f1012
ELEV = (29, 31, 34)        # #1d1f22
LINE = (37, 40, 44)        # #25282c
BRAND = (242, 169, 59)     # #F2A93B
ACCENT_TXT = (245, 185, 87)
TEXT = (229, 227, 222)     # #e5e3de
TEXT2 = (164, 161, 154)    # #a4a19a

TOKEN = re.compile(r"[A-Za-z0-9À-ɏ][A-Za-z0-9À-ɏ.,'’&+/:@#%_\-]*|\s+|.", re.S)
NO_LINE_START = set("，。、：；！？）」』》〉】,.;:!?)]}…·")

SYSTEM_FONT_CANDIDATES = (
    "/System/Library/Fonts/PingFang.ttc",
    "/System/Library/Fonts/Hiragino Sans GB.ttc",
    "/System/Library/Fonts/STHeiti Medium.ttc",
    "/Library/Fonts/Arial Unicode.ttf",
    "/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc",
    "/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
    "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
)


def sha256(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def font_path(region: str, weight: str) -> Path | None:
    name = f"SourceHanSans{region}-{weight}.otf"
    want = FONT_SHA256.get(name)
    path = CACHE / name
    if want and path.exists() and sha256(path) == want:
        return path
    if want:
        url = f"https://raw.githubusercontent.com/adobe-fonts/source-han-sans/{FONT_COMMIT}/SubsetOTF/{region}/{name}"
        try:
            CACHE.mkdir(parents=True, exist_ok=True)
            with tempfile.NamedTemporaryFile(dir=CACHE, delete=False) as tmp:
                with urllib.request.urlopen(url, timeout=15) as r:
                    while chunk := r.read(1 << 20):
                        tmp.write(chunk)
            got = sha256(Path(tmp.name))
            if got == want:
                Path(tmp.name).replace(path)
                return path
            Path(tmp.name).unlink(missing_ok=True)
        except (urllib.error.URLError, TimeoutError, OSError):
            pass
    for cand in SYSTEM_FONT_CANDIDATES:
        p = Path(cand)
        if p.exists():
            return p
    return None


def load_font(region: str, weight: str, size: float) -> ImageFont.FreeTypeFont | ImageFont.ImageFont:
    p = font_path(region, weight)
    if p is not None:
        try:
            return ImageFont.truetype(str(p), round(size * S))
        except OSError:
            pass
    return ImageFont.load_default()


def wrap(text: str, f: ImageFont.ImageFont, width: float) -> list[str]:
    lines, cur = [], ""
    for tok in TOKEN.findall(text):
        if not cur.strip() or tok in NO_LINE_START or f.getlength(cur + tok) <= width:
            cur += tok
        else:
            lines.append(cur.rstrip())
            cur = tok.lstrip()
    if cur.strip():
        lines.append(cur.rstrip())
    return lines


def clamp_lines(lines: list[str], f: ImageFont.ImageFont, width: float, n: int) -> list[str]:
    if len(lines) <= n:
        return lines
    last = lines[n - 1]
    while last and f.getlength(last + "…") > width:
        last = last[:-1]
    return lines[: n - 1] + [last.rstrip(" ,，、") + "…"]


def render(out: Path, *, region: str, title: list[str], subtitle: str, tags: list[str],
           logo: Path) -> None:
    w, h = W * S, H * S
    px = lambda v: round(v * S)

    grad = Image.linear_gradient("L").resize((w, h))
    img = Image.composite(
        Image.new("RGBA", (w, h), BG_BOT + (255,)),
        Image.new("RGBA", (w, h), BG_TOP + (255,)),
        grad,
    )

    # Subtle warm amber radial aura behind the mock editor
    aura = Image.new("RGBA", (w, h), (0, 0, 0, 0))
    ad = ImageDraw.Draw(aura)
    ad.ellipse((px(580), px(-80), px(1320), px(580)), fill=BRAND + (48,))
    ad.ellipse((px(-120), px(260), px(460), px(780)), fill=BRAND + (22,))
    img.alpha_composite(aura.filter(ImageFilter.GaussianBlur(px(90))))

    # Stylized native workbench preview bleeding off the right/bottom edge
    sx, sy, sw, sh = px(660), px(112), px(620), px(580)
    shadow = Image.new("RGBA", (w, h), (0, 0, 0, 0))
    ImageDraw.Draw(shadow).rounded_rectangle((sx, sy + px(16), sx + sw, sy + sh + px(16)), px(18), fill=(0, 0, 0, 140))
    img.alpha_composite(shadow.filter(ImageFilter.GaussianBlur(px(26))))

    panel = Image.new("RGBA", (w, h), (0, 0, 0, 0))
    pd = ImageDraw.Draw(panel)
    pd.rounded_rectangle((sx, sy, sx + sw, sy + sh), px(16), fill=BG_TOP + (255,), outline=LINE + (255,), width=px(1.5))
    # Title bar
    pd.rounded_rectangle((sx, sy, sx + sw, sy + px(42)), px(16), fill=BG_BOT + (255,))
    pd.rectangle((sx, sy + px(26), sx + sw, sy + px(42)), fill=BG_BOT + (255,))
    pd.line((sx, sy + px(42), sx + sw, sy + px(42)), fill=LINE + (255,), width=px(1))
    # Traffic lights
    for i, col in enumerate(((255, 95, 87), (254, 188, 46), (40, 200, 64))):
        cx = sx + px(22 + i * 18)
        cy = sy + px(21)
        pd.ellipse((cx - px(5), cy - px(5), cx + px(5), cy + px(5)), fill=col + (255,))
    # Omnibar pill
    pd.rounded_rectangle((sx + px(170), sy + px(10), sx + px(450), sy + px(32)), px(7), fill=BG_TOP + (255,), outline=LINE + (255,), width=px(1))
    # Left rail + sidebar
    pd.rectangle((sx + px(1), sy + px(43), sx + px(40), sy + sh), fill=BG_BOT + (255,))
    pd.line((sx + px(40), sy + px(43), sx + px(40), sy + sh), fill=LINE + (255,), width=px(1))
    # Active rail icon indicator
    pd.rounded_rectangle((sx + px(12), sy + px(58), sx + px(28), sy + px(74)), px(4), fill=BRAND + (230,))
    # Code lines with Huncrow dark syntax colors
    code_lines = [
        [(90, (240, 168, 72)), (140, (124, 183, 255)), (110, (95, 208, 192))],
        [(60, (107, 110, 117)), (210, (107, 110, 117))],
        [(70, (240, 168, 72)), (120, (229, 227, 222)), (150, (165, 214, 138))],
        [(110, (124, 183, 255)), (90, (243, 139, 122)), (130, (165, 214, 138))],
        [(55, (240, 168, 72)), (170, (95, 208, 192)), (80, (229, 227, 222))],
        [(130, (165, 214, 138)), (110, (124, 183, 255))],
        [(85, (240, 168, 72)), (160, (229, 227, 222)), (95, (243, 139, 122))],
        [(140, (124, 183, 255)), (180, (165, 214, 138))],
        [(65, (107, 110, 117)), (195, (107, 110, 117))],
        [(95, (240, 168, 72)), (130, (95, 208, 192)), (120, (229, 227, 222))],
    ]
    # Current line highlight
    pd.rectangle((sx + px(42), sy + px(138), sx + sw - px(2), sy + px(168)), fill=(242, 169, 59, 24))
    pd.rectangle((sx + px(42), sy + px(138), sx + px(45), sy + px(168)), fill=BRAND + (255,))
    for idx, segs in enumerate(code_lines):
        ly = sy + px(78 + idx * 32)
        lx = sx + px(68)
        # Line number
        pd.rounded_rectangle((sx + px(48), ly + px(3), sx + px(60), ly + px(9)), px(2), fill=(111, 108, 102, 160))
        for seg_w, col in segs:
            pd.rounded_rectangle((lx, ly, lx + px(seg_w), ly + px(11)), px(4), fill=col + (225,))
            lx += px(seg_w + 14)
    img.alpha_composite(panel)

    draw = ImageDraw.Draw(img)
    x, text_w = px(68), px(540)

    # Logo and name
    mark = Image.open(logo).convert("RGBA").resize((px(80), px(80)), Image.LANCZOS)
    img.alpha_composite(mark, (x - px(4), px(58)))
    draw.text((x + px(90), px(98)), "Huncrow", font=load_font(region, "Bold", 40), fill=TEXT, anchor="lm")

    # Title
    tf = load_font(region, "Bold", 54)
    for size in range(60, 40, -2):
        cand = load_font(region, "Bold", size)
        if all(cand.getlength(part) <= text_w for part in title):
            tf = cand
            lines = title
            break
    else:
        lines = clamp_lines([line for part in title for line in wrap(part, tf, text_w)], tf, text_w, 3)

    y = px(188)
    step = round(getattr(tf, "size", px(54)) * 1.22)
    for i, line in enumerate(lines):
        fill_col = ACCENT_TXT if i == len(lines) - 1 else TEXT
        draw.text((x, y), line, font=tf, fill=fill_col, anchor="la")
        y += step

    # Subtitle
    sf = load_font(region, "Regular", 23)
    y += px(24)
    for line in clamp_lines(wrap(subtitle, sf, text_w), sf, text_w, 3):
        draw.text((x, y), line, font=sf, fill=TEXT2, anchor="la")
        y += round(getattr(sf, "size", px(23)) * 1.52)

    # Tags along bottom
    tag_font = load_font(region, "Regular", 19)
    tx, ty, th = x, px(H - 64 - 42), px(42)
    pills = Image.new("RGBA", (w, h), (0, 0, 0, 0))
    ppd = ImageDraw.Draw(pills)
    for tag in tags:
        tw = round(tag_font.getlength(tag)) + px(34)
        if tx + tw > x + px(560):
            break
        ppd.rounded_rectangle((tx, ty, tx + tw, ty + th), th // 2,
                              fill=BRAND + (34,), outline=BRAND + (120,), width=px(1.5))
        ppd.text((tx + tw // 2, ty + th // 2), tag, font=tag_font, fill=ACCENT_TXT, anchor="mm")
        tx += tw + px(10)
    img.alpha_composite(pills)

    out.parent.mkdir(parents=True, exist_ok=True)
    img.resize((W, H), Image.LANCZOS).convert("RGB").save(out, "PNG", optimize=True)
