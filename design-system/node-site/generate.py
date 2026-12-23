#!/usr/bin/env python3
"""Generate a per-node Avari Cluster placeholder landing page.

Usage:
  python3 generate.py --all --out preview
  python3 generate.py --name Rivendell --out /var/www/rivendell
  python3 generate.py --config site.json --out /var/www/node-site

No dependencies beyond the Python standard library. The generated HTML is
fully self-contained: inline CSS and media, no external requests.
"""
from __future__ import annotations

import argparse
import base64
import hashlib
import html
import json
import re
import sys
from pathlib import Path
from urllib.parse import quote

try:
    from graphics import ICONS, SCENES
except ImportError:  # running from another cwd via runpy/importlib
    sys.path.insert(0, str(Path(__file__).resolve().parent))
    from graphics import ICONS, SCENES

HERE = Path(__file__).resolve().parent
PRESETS_PATH = HERE / "presets.json"
TEMPLATE_PATH = HERE / "template.html"
COLOR_RE = re.compile(r"^(#[0-9A-Fa-f]{3,8}|rgba?\([0-9., %]+\))$")
SLUG_RE = re.compile(r"^[a-z0-9][a-z0-9-]{0,63}$")

FALLBACK_PALETTES = [
    {"bg": "#07131C", "surface": "#0D1D2A", "surface2": "#122636", "accent": "#D6A44A", "accent_soft": "rgba(214,164,74,.16)", "secondary": "#8FE4DA", "ink": "#F6F0E4", "muted": "#A9B8C2"},
    {"bg": "#07161A", "surface": "#0E2427", "surface2": "#143038", "accent": "#D6A44A", "accent_soft": "rgba(214,164,74,.16)", "secondary": "#8FE4DA", "ink": "#F6F0E4", "muted": "#A8BCB8"},
    {"bg": "#0D0C14", "surface": "#181626", "surface2": "#221F35", "accent": "#B9A7E6", "accent_soft": "rgba(185,167,230,.16)", "secondary": "#C9C2E8", "ink": "#F6F0E4", "muted": "#B4B0C4"},
    {"bg": "#0A1410", "surface": "#11211A", "surface2": "#182D23", "accent": "#C7B36A", "accent_soft": "rgba(199,179,106,.16)", "secondary": "#7FC8A2", "ink": "#F6F0E4", "muted": "#A9BEB2"},
]


def load_presets(path: Path = PRESETS_PATH) -> dict:
    return json.loads(path.read_text(encoding="utf-8"))


def slugify(name: str) -> str:
    slug = re.sub(r"[^a-z0-9]+", "-", name.lower()).strip("-")
    return slug or "node"


def fallback_preset(name: str) -> dict:
    digest = hashlib.sha256(name.encode("utf-8")).digest()
    palette = dict(FALLBACK_PALETTES[digest[0] % len(FALLBACK_PALETTES)])
    monogram = "".join(part[0] for part in re.split(r"[\s_-]+", name) if part)[:2].upper() or "A"
    return {
        "slug": slugify(name),
        "name": name,
        "role": "Node",
        "role_ru": "Узел сети",
        "epigraph": "Узел Avari Cluster",
        "tagline": "Страница узла готовится.",
        "motif": "generic",
        "monogram": monogram,
        "status": "Скоро",
        "palette": palette,
    }


def build_model(name: str, presets: dict, overrides: dict | None = None) -> dict:
    base = dict(presets.get(name) or fallback_preset(name))
    base.setdefault("name", name)
    base.setdefault("slug", slugify(name))
    base.setdefault("role", "Node")
    base.setdefault("role_ru", "Узел сети")
    base.setdefault("country", "—")
    base.setdefault("epigraph", "Узел Avari Cluster")
    base.setdefault("tagline", "Страница узла готовится.")
    base.setdefault("motif", "generic")
    base.setdefault("monogram", name[:2].upper())
    base.setdefault("status", "Скоро")
    palette = dict(base.get("palette") or {})
    base["palette"] = palette
    for key, value in (overrides or {}).items():
        if key == "palette" and isinstance(value, dict):
            palette.update(value)
        elif key in ("name", "slug", "role", "role_ru", "country", "epigraph", "tagline", "motif", "monogram", "status", "location", "domain"):
            base[key] = value
        elif key not in ("palette",):
            raise ValueError(f"unknown config field: {key}")
    if not SLUG_RE.match(str(base["slug"])):
        raise ValueError(f"invalid slug: {base['slug']!r}")
    for field in ("name", "role", "role_ru", "country", "epigraph", "tagline", "monogram", "status"):
        if not isinstance(base.get(field), str) or not base[field].strip():
            raise ValueError(f"missing field: {field}")
    defaults = {
        "bg": "#07131C", "surface": "#0D1D2A", "surface2": "#122636",
        "accent": "#D6A44A", "accent_soft": "rgba(214,164,74,.16)",
        "secondary": "#8FE4DA", "ink": "#F6F0E4", "muted": "#A9B8C2",
    }
    for key, value in defaults.items():
        palette.setdefault(key, value)
        if not isinstance(palette[key], str) or not COLOR_RE.match(palette[key]):
            raise ValueError(f"invalid palette color {key}: {palette[key]!r}")
    return base


TOKENS = ("BG", "SURFACE", "SURFACE2", "ACCENT", "ACCENT_SOFT", "SECONDARY", "INK", "MUTED")


def fill_tokens(text: str, palette: dict, style: str = "braces") -> str:
    out = text
    for key in TOKENS:
        value = palette[key.lower()]
        if style == "dunder":
            out = out.replace(f"__{key}__", value)
        else:
            out = out.replace("{" + key + "}", value)
    return out


def icon_inner(motif: str, palette: dict) -> str:
    art = ICONS.get(motif, ICONS["generic"])
    raw = art["primary"] + art["accent"]
    return fill_tokens(raw, palette)


def icon_svg(motif: str, palette: dict, css_class: str = "emblem__icon") -> str:
    return (
        f'<svg class="{css_class}" viewBox="0 0 64 64" fill="none" '
        f'stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">'
        f'{icon_inner(motif, palette)}</svg>'
    )


def favicon_href(motif: str, palette: dict) -> str:
    svg = (
        f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">'
        f'<rect x="2" y="2" width="60" height="60" rx="15" fill="{palette["bg"]}" '
        f'stroke="{palette["accent"]}" stroke-opacity=".72" stroke-width="2"/>'
        f'{icon_inner(motif, palette)}</svg>'
    )
    return "data:image/svg+xml," + quote(svg, safe="")


COUNTRY_FLAGS = {
    "Россия": "🇷🇺",
    "Нидерланды": "🇳🇱",
    "Германия": "🇩🇪",
    "Чехия": "🇨🇿",
    "Финляндия": "🇫🇮",
    "США": "🇺🇸",
}


def country_label(country: str) -> str:
    name = html.escape(country)
    flag = COUNTRY_FLAGS.get(country)
    if not flag:
        return name
    return f'<span class="country"><span class="country__flag" aria-hidden="true">{flag}</span> {name}</span>'


def asset_uri(filename: str, media_type: str) -> str:
    data = base64.b64encode((HERE / "assets" / filename).read_bytes()).decode("ascii")
    return f"data:image/{media_type};base64,{data}"


def png_icon(photo: str, css_class: str) -> str:
    return f'<img class="{css_class}" src="{asset_uri(f"icons/{photo}-128.png", "png")}" alt="">'


def mix_hex(a: str, b: str, t: float) -> str:
    a = a.lstrip("#")
    b = b.lstrip("#")
    if len(a) == 3:
        a = "".join(ch * 2 for ch in a)
    if len(b) == 3:
        b = "".join(ch * 2 for ch in b)
    if len(a) != 6 or len(b) != 6:
        return a if t < .5 else b
    try:
        av = [int(a[i:i + 2], 16) for i in (0, 2, 4)]
        bv = [int(b[i:i + 2], 16) for i in (0, 2, 4)]
    except ValueError:
        return a if t < .5 else b
    out = [round(x + (y - x) * t) for x, y in zip(av, bv)]
    return "#" + "".join(f"{v:02X}" for v in out)


def scene_tokens(palette: dict) -> dict:
    bg = palette["bg"]
    surface = palette["surface"]
    surface2 = palette["surface2"]
    accent = palette["accent"]
    secondary = palette["secondary"]
    muted = palette["muted"]
    # Cinematic contrast: deeper sky, warmer/lighter midground layers, bright rim light.
    return {
        "bg": mix_hex(bg, "#000000", .22),
        "surface": mix_hex(surface2, secondary, .10),
        "surface2": mix_hex(surface2, accent, .20),
        "accent": accent,
        "accent_soft": palette["accent_soft"],
        "secondary": secondary,
        "ink": palette["ink"],
        "muted": mix_hex(muted, secondary, .18),
    }


def scene_svg(motif: str, palette: dict) -> str:
    scene = SCENES.get(motif, SCENES["generic"])
    scene = fill_tokens(scene, scene_tokens(palette), style="dunder")
    return (
        '<svg class="scene__svg" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1200 700" '
        'preserveAspectRatio="xMidYMid slice" aria-hidden="true">'
        f'{scene}</svg>'
    )


PHOTO_SCENE_STYLE = """
    .frame--photo .scene { filter: none; }
    .frame--photo .scene__image {
      display: block;
      width: 100%;
      height: 100%;
      object-fit: cover;
      object-position: 79% 59%;
    }
    .frame--photo::before {
      background: linear-gradient(90deg, rgba(9, 12, 16, .94), rgba(9, 12, 16, .72) 36%, transparent 67%);
    }
    .frame--photo .hero { row-gap: 18px; }
    .frame--photo .hero > * { grid-column: 1; }
    .frame--photo .emblem {
      order: -1;
      min-height: 0;
      justify-self: start;
    }
    .frame--photo .emblem__seal {
      width: clamp(72px, 8vw, 94px);
      border: 0;
      background: none;
      box-shadow: none;
    }
    .frame--photo .emblem__icon {
      width: 100%;
      height: 100%;
      filter: none;
    }
    .frame--photo .emblem__seal::before,
    .frame--photo .emblem__seal::after { display: none; }
    @media (max-width: 760px) {
      .frame--photo .hero { padding-bottom: clamp(180px, 52vw, 350px); }
      .frame--photo .scene {
        top: auto;
        height: clamp(240px, 68vw, 480px);
        mask-image: linear-gradient(transparent, black 27%);
      }
      .frame--photo .scene__image { object-position: right 55%; }
      .frame--photo::before { background: none; }
    }"""


def render(model: dict, template: str) -> str:
    esc = lambda value: html.escape(str(value), quote=True)
    palette = model["palette"]
    optional = []
    if model.get("location"):
        optional.append(f'<span>{esc(model["location"])}</span>')
    if model.get("domain"):
        optional.append(f'<span>{esc(model["domain"])}</span>')
    optional_html = "\n        ".join(optional)
    motif = model.get("motif", "generic")
    photo = model.get("photo")
    if photo:
        if not isinstance(photo, str) or not SLUG_RE.fullmatch(photo):
            raise ValueError(f"invalid photo asset name: {photo!r}")
        scene = f'<img class="scene__image" alt="" src="{asset_uri(f"{photo}.webp", "webp")}">'
        icon = png_icon(photo, "emblem__icon")
        favicon = asset_uri(f"icons/{photo}-128.png", "png")
        favicon_type = "image/png"
    else:
        scene = scene_svg(motif, palette)
        icon = icon_svg(motif, palette)
        favicon = favicon_href(motif, palette)
        favicon_type = "image/svg+xml"

    replacements = {
        "{{NAME}}": esc(model["name"]),
        "{{ROLE}}": esc(model["role"]),
        "{{ROLE_RU}}": esc(model["role_ru"]),
        "{{COUNTRY}}": country_label(model["country"]),
        "{{EPIGRAPH}}": esc(model["epigraph"]),
        "{{TAGLINE}}": esc(model["tagline"]),
        "{{STATUS}}": esc(model["status"]),
        "{{BG}}": palette["bg"],
        "{{SURFACE}}": palette["surface"],
        "{{SURFACE2}}": palette["surface2"],
        "{{ACCENT}}": palette["accent"],
        "{{ACCENT_SOFT}}": palette["accent_soft"],
        "{{SECONDARY}}": palette["secondary"],
        "{{INK}}": palette["ink"],
        "{{MUTED}}": palette["muted"],
        "{{ICON}}": icon,
        "{{SCENE_CONTENT}}": scene,
        "{{SCENE_MODIFIER}}": " frame--photo" if photo else "",
        "{{SCENE_STYLE}}": PHOTO_SCENE_STYLE + "\n" if photo else "",
        "{{FAVICON_HREF}}": favicon,
        "{{FAVICON_TYPE}}": favicon_type,
        "{{OPTIONAL_META}}": optional_html,
    }
    out = template
    for key, value in replacements.items():
        out = out.replace(key, value)
    if "{{" in out:
        raise ValueError("unrendered template placeholder")
    return out


def render_gallery(models: list[dict]) -> str:
    esc = lambda value: html.escape(str(value), quote=True)
    cards = []
    for model in models:
        palette = model["palette"]
        photo = model.get("photo")
        if photo:
            scene = f'<img class="card__scene" src="{asset_uri(f"{photo}.webp", "webp")}" alt="" loading="lazy">'
            icon = png_icon(photo, "card__badge")
        else:
            scene = ""
            icon = icon_svg(model.get("motif", "generic"), palette, "card__badge")
        cards.append(f'''
      <a class="card" href="{esc(model['slug'])}/index.html" style="--bg:{palette['bg']};--surface:{palette['surface']};--surface2:{palette['surface2']};--accent:{palette['accent']};--accent-soft:{palette['accent_soft']};--secondary:{palette['secondary']};--ink:{palette['ink']};--muted:{palette['muted']}">
        {scene}
        <span class="card__body">
          {icon}
          <span class="card__role">{country_label(model['country'])} · {esc(model['role_ru'])}</span>
          <strong class="card__name">{esc(model['name'])}</strong>
          <span class="card__epigraph">{esc(model['epigraph'])}</span>
        </span>
      </a>''')
    return f'''<!doctype html>
<html lang="ru">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Avari Cluster · заглушки узлов</title>
  <style>
    :root {{ color-scheme: dark; --ink:#F6F0E4; --muted:#A9B8C2; --line:rgba(246,240,228,.14); --bg:#07090F; --surface:#0E1118; }}
    * {{ box-sizing:border-box; }}
    body {{ margin:0; padding:clamp(20px,4vw,56px); background:var(--bg); color:var(--ink); font-family:"Inter",-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif; line-height:1.5; }}
    header {{ max-width:1180px; margin:0 auto 28px; }}
    .eyebrow {{ margin:0 0 10px; color:#D6A44A; font:600 11px/1.4 ui-monospace,SFMono-Regular,Menlo,monospace; letter-spacing:.16em; text-transform:uppercase; }}
    h1 {{ margin:0; font-size:clamp(34px,5vw,56px); letter-spacing:-.04em; line-height:1.05; }}
    p {{ color:var(--muted); max-width:70ch; margin:12px 0 0; }}
    .grid {{ max-width:1180px; margin:0 auto; display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%, 320px),1fr)); gap:16px; }}
    .card {{
      position:relative; isolation:isolate; display:grid; align-items:end; min-height:220px;
      overflow:hidden; padding:22px; text-decoration:none; color:var(--ink); background:var(--surface);
      border:1px solid var(--line); border-radius:18px; transition:border-color .15s ease;
    }}
    .card:hover, .card:focus-visible {{ border-color:var(--accent); }}
    .card:focus-visible {{ outline:2px solid var(--accent); outline-offset:3px; }}
    .card__scene {{ position:absolute; inset:0; width:100%; height:100%; object-fit:cover; object-position:80% 56%; z-index:-2; }}
    .card::before {{
      content:""; position:absolute; inset:0; z-index:-1;
      background:linear-gradient(90deg, rgba(6,9,13,.94), rgba(6,9,13,.73) 36%, transparent 76%),
        linear-gradient(0deg, rgba(6,9,13,.62), transparent 49%);
    }}
    .card__badge {{ display:block; width:64px; height:64px; margin-bottom:13px; }}
    .card__body {{ display:grid; justify-items:start; gap:5px; min-width:0; max-width:73%; }}
    .country {{ white-space:nowrap; }}
    .country__flag {{ font:normal 13px/1 "Apple Color Emoji","Segoe UI Emoji","Noto Color Emoji",sans-serif; letter-spacing:0; vertical-align:middle; }}
    .card__role {{ color:var(--accent); font:600 10px/1.3 ui-monospace,SFMono-Regular,Menlo,monospace; letter-spacing:.12em; text-transform:uppercase; }}
    .card__name {{ font-size:clamp(25px,3vw,34px); letter-spacing:-.03em; line-height:1.1; overflow-wrap:anywhere; }}
    .card__epigraph {{ color:var(--secondary); font-family:"Iowan Old Style","Palatino Linotype",Palatino,Georgia,serif; font-style:italic; font-size:14px; }}
  </style>
</head>
<body>
  <header>
    <p class="eyebrow">Avari Cluster</p>
    <h1>Узлы сети</h1>
  </header>
  <section class="grid">{''.join(cards)}
  </section>
</body>
</html>
'''


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--all", action="store_true", help="generate all preset nodes plus gallery")
    parser.add_argument("--name", help="generate one node by name")
    parser.add_argument("--config", type=Path, help="JSON file with node overrides (name required)")
    parser.add_argument("--out", type=Path, default=Path("preview"), help="output directory")
    parser.add_argument("--presets", type=Path, default=PRESETS_PATH)
    parser.add_argument("--archive-out", type=Path, help="write generated HTML into a deterministic tar.gz archive")
    args = parser.parse_args()
    if not args.all and not args.name and not args.config:
        parser.error("use --all, --name or --config")

    template = TEMPLATE_PATH.read_text(encoding="utf-8")
    presets = load_presets(args.presets)
    out = args.out
    out.mkdir(parents=True, exist_ok=True)
    generated = []

    if args.all:
        models = [build_model(name, presets) for name in presets]
        for model in models:
            target = out / model["slug"]
            target.mkdir(parents=True, exist_ok=True)
            page = render(model, template)
            (target / "index.html").write_text(page, encoding="utf-8")
            generated.append((model["slug"] + "/index.html", page))
        gallery = render_gallery(models)
        (out / "index.html").write_text(gallery, encoding="utf-8")
        generated.append(("index.html", gallery))
        print(f"generated {len(models)} node pages + gallery in {out}")
    else:
        overrides = {}
        if args.config:
            loaded = json.loads(args.config.read_text(encoding="utf-8"))
            if not isinstance(loaded, dict):
                raise ValueError("config must be a JSON object")
            overrides = loaded
            name = overrides.get("name") or args.name
        else:
            name = args.name
        if not isinstance(name, str) or not name.strip():
            raise ValueError("node name is required")
        model = build_model(name, presets, overrides)
        page = render(model, template)
        (out / "index.html").write_text(page, encoding="utf-8")
        generated.append(("index.html", page))
        print(f"generated {model['name']} -> {out / 'index.html'}")

    if args.archive_out:
        import io
        import tarfile

        args.archive_out.parent.mkdir(parents=True, exist_ok=True)
        with tarfile.open(args.archive_out, "w:gz", compresslevel=9) as tar:
            for arcname, content in sorted(generated):
                data = content.encode("utf-8")
                info = tarfile.TarInfo(arcname)
                info.size = len(data)
                info.mode = 0o644
                info.uid = info.gid = 0
                info.uname = info.gname = ""
                info.mtime = 0
                tar.addfile(info, io.BytesIO(data))
        print(f"archived -> {args.archive_out}")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, ValueError, json.JSONDecodeError) as exc:
        print(f"node-site: {exc}", file=sys.stderr)
        sys.exit(1)
