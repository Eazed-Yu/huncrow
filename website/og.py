#!/usr/bin/env python3
"""Generates Huncrow's 1200×630 Open Graph images, one per website language,
into website/og/<lang>.png. The PNGs are committed: build.py copies them into
the site, and README.md / README_ZH.md show them as banners.

The card is an HTML page rendered by headless Chrome. Text is set in the
locally installed Source Han Sans (思源黑体); the script stops if it is not
installed rather than falling back to another font. Colors are Huncrow's dark
palette (internal/theme/theme.go), icons are the repository's Lucide SVGs.

Re-run after changing the "og" / "meta.og_title" texts in i18n/, the logo or
the screenshots in docs/:

    python3 website/og.py                    # every language
    python3 website/og.py --lang zh-Hans     # one language
    python3 website/og.py --keep-html        # also keep og/<lang>.html for inspection

Needs Pillow (website/requirements.txt) and Google Chrome, Chromium or Edge
(set CHROME=/path/to/browser if it is not found).
"""

from __future__ import annotations

import argparse
import html
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

from PIL import Image, ImageFont

HERE = Path(__file__).resolve().parent
REPO = HERE.parent
OUT = HERE / "og"
W, H = 1200, 630

# Website language -> (screenshot suffix in docs/, preferred Source Han Sans regions)
LANGS = {
    "en": ("", ("SC", "CN", "TC", "TW", "HK", "J", "K")),
    "zh-Hans": ("-zh", ("SC", "CN", "TC", "TW", "HK", "J", "K")),
    "zh-Hant": ("-zh", ("TC", "TW", "HK", "SC", "CN", "J", "K")),
}
WEIGHTS = ("Regular", "Medium", "Bold", "Heavy")
FEATURE_ICONS = ("square-code", "git-branch", "terminal", "columns-2", "eye", "palette")
STAT_ICONS = ("zap", "cpu", "monitor")
ICON_DIRS = (HERE / "icons", REPO / "internal" / "icons" / "svg")

TITLE_WIDTH = 560  # px available to each headline line
TITLE_SIZES = range(58, 39, -1)


def fail(msg: str) -> None:
    sys.exit(f"og.py: {msg}")


# ---------------------------------------------------------------- fonts


def font_dirs() -> list[Path]:
    home = Path.home()
    dirs = [home / "Library/Fonts", Path("/Library/Fonts"), Path("/System/Library/Fonts"),
            home / ".local/share/fonts", home / ".fonts", Path("/usr/local/share/fonts"), Path("/usr/share/fonts")]
    for var in ("WINDIR", "LOCALAPPDATA"):
        if os.environ.get(var):
            base = Path(os.environ[var])
            dirs.append(base / "Fonts" if var == "WINDIR" else base / "Microsoft/Windows/Fonts")
    return [d for d in dirs if d.is_dir()]


FONT_NAME = re.compile(r"SourceHanSans(?P<region>[A-Z]{0,2})-(?P<weight>[A-Za-z]+)\.(otf|ttf|ttc|otc)$")


def find_fonts(regions: tuple[str, ...]) -> dict[str, Path]:
    """Installed Source Han Sans files by weight, preferring the given regions."""
    found: dict[tuple[str, str], Path] = {}
    for d in font_dirs():
        for p in d.rglob("SourceHanSans*"):
            m = FONT_NAME.match(p.name)
            if m and m["weight"] in WEIGHTS:
                found.setdefault((m["region"], m["weight"]), p)
    fonts = {}
    for weight in WEIGHTS:
        for region in (*regions, ""):  # "" is the Pan-CJK SourceHanSans-*.ttc
            if (region, weight) in found:
                fonts[weight] = found[(region, weight)]
                break
    for weight in ("Regular", "Bold"):
        if weight not in fonts:
            fail(f"Source Han Sans (思源黑体) {weight} is not installed; searched {', '.join(map(str, font_dirs()))}")
    fonts.setdefault("Medium", fonts["Regular"])
    fonts.setdefault("Heavy", fonts["Bold"])
    return fonts


def font_faces(fonts: dict[str, Path]) -> str:
    css = []
    for weight, num in zip(WEIGHTS, (400, 500, 700, 900)):
        css.append(f'@font-face{{font-family:"OG Sans";font-weight:{num};'
                   f'src:url("{fonts[weight].as_uri()}")}}')
    return "\n".join(css)


def title_size(lines: list[str], bold: Path) -> int:
    for size in TITLE_SIZES:
        f = ImageFont.truetype(str(bold), size)
        if all(f.getlength(line) <= TITLE_WIDTH for line in lines):
            return size
    return TITLE_SIZES[-1]


# ---------------------------------------------------------------- card


def icon(name: str) -> str:
    for d in ICON_DIRS:
        p = d / f"{name}.svg"
        if p.exists():
            svg = re.sub(r"<!--.*?-->\s*", "", p.read_text("utf-8"), flags=re.S).strip()
            svg = re.sub(r'\s(class|width|height)="[^"]*"', "", svg[: svg.index(">")]) + svg[svg.index(">"):]
            return svg.replace("<svg", '<svg class="i" aria-hidden="true"', 1)
    fail(f"no icon {name}.svg in {', '.join(map(str, ICON_DIRS))}")
    return ""


CSS = """
*{margin:0;padding:0;box-sizing:border-box}
html,body{width:1200px;height:630px;overflow:hidden}
body{position:relative;font-family:"OG Sans",sans-serif;color:#e5e3de;-webkit-font-smoothing:antialiased;
  background:
    radial-gradient(640px 520px at 96% 4%,rgba(242,169,59,.24),transparent 70%),
    radial-gradient(520px 420px at -6% 108%,rgba(242,169,59,.10),transparent 70%),
    linear-gradient(160deg,#17181b 0%,#121315 45%,#0e0f11 100%)}
body::before{content:"";position:absolute;inset:0;
  background-image:radial-gradient(rgba(255,255,255,.05) 1px,transparent 1.2px);background-size:24px 24px;
  -webkit-mask-image:linear-gradient(100deg,#000 0%,rgba(0,0,0,.35) 55%,transparent 80%)}
.bar{position:absolute;left:0;top:0;width:100%;height:5px;background:linear-gradient(90deg,#F2A93B,rgba(242,169,59,.15) 70%,transparent)}
.left{position:absolute;left:68px;top:54px;width:580px}
.brand{display:flex;align-items:center;gap:16px}
.brand img{width:68px;height:68px;filter:drop-shadow(0 8px 18px rgba(242,169,59,.28))}
.name{font-size:38px;font-weight:900;letter-spacing:-.01em;line-height:1}
.eyebrow{margin-top:9px;font-size:16px;font-weight:500;color:#f5b957;letter-spacing:.04em}
h1{margin-top:36px;font-weight:900;line-height:1.2;letter-spacing:-.01em;white-space:nowrap}
h1 span{display:block}
h1 span:last-child{color:#f5b957}
.lead{margin-top:16px;width:540px;word-break:keep-all;line-break:strict;font-size:19px;line-height:1.6;color:#a4a19a;
  display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden}
.feats{margin-top:26px;display:grid;grid-template-columns:repeat(3,auto);justify-content:start;column-gap:26px;row-gap:14px}
.feat{display:flex;align-items:center;gap:10px;font-size:17px;font-weight:500;white-space:nowrap}
.feat .ic{width:32px;height:32px;border-radius:8px;display:grid;place-items:center;
  background:rgba(242,169,59,.13);border:1px solid rgba(242,169,59,.28);color:#f5b957}
.i{width:18px;height:18px;stroke-width:2}
.stats{position:absolute;left:68px;bottom:50px;display:flex;gap:10px}
.stat{display:flex;align-items:center;gap:8px;height:38px;padding:0 15px;border-radius:19px;font-size:15px;font-weight:500;
  color:#e5e3de;background:#1d1f22;border:1px solid #2c2f34;white-space:nowrap}
.stat .i{width:16px;height:16px;color:#F2A93B}
.shot{position:absolute;left:688px;top:118px;width:800px;transform:perspective(1600px) rotateY(-11deg) rotateX(3deg);
  transform-origin:left center;filter:drop-shadow(0 30px 50px rgba(0,0,0,.6)) drop-shadow(0 0 1px rgba(255,255,255,.25))}
.shot img{display:block;width:100%;border-radius:14px}
.glow{position:absolute;left:660px;top:90px;width:620px;height:520px;border-radius:50%;
  background:radial-gradient(closest-side,rgba(242,169,59,.20),transparent);filter:blur(20px)}
"""


def card(lang: str, t: dict, fonts: dict[str, Path]) -> str:
    suffix, _ = LANGS[lang]
    og, lines = t["og"], t["meta"]["og_title"]
    if len(og["features"]) != len(FEATURE_ICONS) or len(og["stats"]) != len(STAT_ICONS):
        fail(f"{lang}.json: og.features needs {len(FEATURE_ICONS)} items and og.stats {len(STAT_ICONS)}")
    e = html.escape
    feats = "".join(f'<div class="feat"><span class="ic">{icon(i)}</span>{e(x)}</div>'
                    for i, x in zip(FEATURE_ICONS, og["features"]))
    stats = "".join(f'<div class="stat">{icon(i)}{e(x)}</div>' for i, x in zip(STAT_ICONS, og["stats"]))
    shot = REPO / "docs" / f"editor{suffix}.webp"
    logo = REPO / "resources" / "icon.png"
    for p in (shot, logo):
        if not p.exists():
            fail(f"missing {p.relative_to(REPO)}")
    return f"""<!doctype html>
<html lang="{lang}"><head><meta charset="utf-8"><style>{font_faces(fonts)}{CSS}</style></head>
<body>
<div class="bar"></div>
<div class="glow"></div>
<div class="shot"><img src="{shot.as_uri()}" alt=""></div>
<div class="left">
  <div class="brand"><img src="{logo.as_uri()}" alt=""><div><div class="name">Huncrow</div><div class="eyebrow">{e(og["eyebrow"])}</div></div></div>
  <h1 style="font-size:{title_size(lines, fonts["Heavy"])}px">{"".join(f"<span>{e(x)}</span>" for x in lines)}</h1>
  <p class="lead">{e(og["lead"])}</p>
  <div class="feats">{feats}</div>
</div>
<div class="stats">{stats}</div>
</body></html>
"""


# ---------------------------------------------------------------- render


def chrome() -> str:
    cands = [os.environ.get("CHROME", ""),
             "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
             "/Applications/Chromium.app/Contents/MacOS/Chromium",
             "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
             *(shutil.which(n) or "" for n in ("google-chrome", "google-chrome-stable", "chromium",
                                               "chromium-browser", "chrome", "msedge"))]
    for c in cands:
        if c and Path(c).exists():
            return c
    fail("Google Chrome, Chromium or Edge not found; set CHROME=/path/to/browser")
    return ""


def render(page: Path, out: Path, browser: str) -> None:
    with tempfile.TemporaryDirectory() as tmp:
        shot = Path(tmp) / "shot.png"
        cmd = [browser, "--headless=new", "--disable-gpu", "--hide-scrollbars", "--no-first-run",
               "--allow-file-access-from-files", f"--user-data-dir={tmp}/profile",
               "--force-device-scale-factor=1", f"--window-size={W},{H}", "--virtual-time-budget=5000",
               f"--screenshot={shot}", page.as_uri()]
        r = subprocess.run(cmd, capture_output=True, text=True, timeout=120)
        if not shot.exists():
            fail(f"Chrome did not write a screenshot:\n{r.stderr.strip()}")
        img = Image.open(shot).convert("RGB")
        if img.size != (W, H):
            img = img.crop((0, 0, W, H))
        out.parent.mkdir(parents=True, exist_ok=True)
        img.save(out, "PNG", optimize=True)


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--lang", action="append", choices=list(LANGS), help="language to draw (repeatable; default all)")
    ap.add_argument("--keep-html", action="store_true", help="keep og/<lang>.html next to the PNG")
    args = ap.parse_args()

    browser = chrome()
    for lang in args.lang or LANGS:
        t = json.loads((HERE / "i18n" / f"{lang}.json").read_text("utf-8"))
        fonts = find_fonts(LANGS[lang][1])
        page = OUT / f"{lang}.html"
        OUT.mkdir(exist_ok=True)
        page.write_text(card(lang, t, fonts), "utf-8")
        try:
            render(page, OUT / f"{lang}.png", browser)
        finally:
            if not args.keep_html:
                page.unlink(missing_ok=True)
        print(f"og/{lang}.png  ({', '.join(sorted({p.name for p in fonts.values()}))})")


if __name__ == "__main__":
    main()
