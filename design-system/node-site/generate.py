#!/usr/bin/env python3
"""Generate a per-node Avari Cluster placeholder landing page.

Usage:
  python3 generate.py --all --out preview
  python3 generate.py --name Rivendell --out /var/www/rivendell
  python3 generate.py --config site.json --out /var/www/node-site

No dependencies beyond the Python standard library. The generated HTML is
fully self-contained: inline CSS and inline SVG, no external requests.
"""
from __future__ import annotations

import argparse
import hashlib
import html
import json
import re
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
PRESETS_PATH = HERE / "presets.json"
TEMPLATE_PATH = HERE / "template.html"
COLOR_RE = re.compile(r"^(#[0-9A-Fa-f]{3,8}|rgba?\([0-9., %]+\))$")
SLUG_RE = re.compile(r"^[a-z0-9][a-z0-9-]{0,63}$")

MOTIFS = {
    "watchtower": """
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 400" fill="none" stroke="currentColor" stroke-width="1.2">
  <circle cx="200" cy="200" r="172" stroke-opacity=".55"/>
  <circle cx="200" cy="200" r="142" stroke-dasharray="2 10" stroke-opacity=".5"/>
  <path d="M168 318V150h64v168M160 150l40-58 40 58M180 150v-26h40v26M180 118h40M178 196h44M178 236h44M178 276h44" stroke-opacity=".85"/>
  <path d="M200 54v42M168 92h64M136 318h128M118 340h164" stroke-opacity=".6"/>
  <path d="M104 174h44M252 174h44M96 214h52M252 214h52" stroke-opacity=".4"/>
</svg>""",
    "valley": """
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 400" fill="none" stroke="currentColor" stroke-width="1.2">
  <circle cx="200" cy="200" r="172" stroke-opacity=".45"/>
  <path d="M28 300c48-58 84-58 122-12s70 50 112 4 70-46 110-8M28 336c48-58 84-58 122-12s70 50 112 4 70-46 110-8M38 254c44-42 78-40 114-10s58 38 96 8 58-28 96-4" stroke-opacity=".7"/>
  <path d="M108 276V130l44 30 48-64 48 64 44-30v146" stroke-opacity=".85"/>
  <path d="M152 160v116M200 96v180M248 160v116M108 130l40 32M292 130l-40 32M84 276h232" stroke-opacity=".5"/>
  <path d="M76 104c34-22 70-30 108-30" stroke-opacity=".35"/>
</svg>""",
    "halls": """
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 400" fill="none" stroke="currentColor" stroke-width="1.2">
  <circle cx="200" cy="200" r="172" stroke-opacity=".45"/>
  <path d="M64 330V164c0-62 60-110 136-110s136 48 136 110v166M92 330V174c0-48 48-88 108-88s108 40 108 88v156" stroke-opacity=".8"/>
  <path d="M126 330V190c0-30 32-58 74-58s74 28 74 58v140M154 330v-40h92v40M154 242h92M200 74v52M70 330h260" stroke-opacity=".65"/>
  <path d="M74 112h44M282 112h44M54 330V190M346 330V190" stroke-opacity=".4"/>
  <path d="M176 202h48" stroke-opacity=".5"/>
</svg>""",
    "blade": """
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 400" fill="none" stroke="currentColor" stroke-width="1.2">
  <circle cx="200" cy="200" r="172" stroke-opacity=".45"/>
  <path d="M92 308 304 76M126 318l30-8 10-34M304 76l8 30-34 10" stroke-opacity=".9"/>
  <path d="M132 270 250 142M172 330l58-58M216 98l16 16M230 84l18 18" stroke-opacity=".55"/>
  <path d="M96 116l10 22 22 4-18 14 6 24-20-12-20 12 6-24-18-14 22-4z" stroke-opacity=".75"/>
  <path d="M302 236l8 16 16 3-13 10 4 18-15-9-15 9 4-18-13-10 16-3z" stroke-opacity=".55"/>
  <circle cx="200" cy="200" r="112" stroke-dasharray="3 12" stroke-opacity=".4"/>
  <path d="M118 282h38M244 118h38" stroke-opacity=".4"/>
</svg>""",
    "crossroads": """
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 400" fill="none" stroke="currentColor" stroke-width="1.2">
  <circle cx="200" cy="200" r="172" stroke-opacity=".45"/>
  <path d="M200 36v328M36 200h328M100 100l200 200M300 100 100 300" stroke-opacity=".45"/>
  <circle cx="200" cy="200" r="68" stroke-opacity=".85"/>
  <circle cx="200" cy="200" r="106" stroke-dasharray="4 10" stroke-opacity=".5"/>
  <path d="M200 92l16 26 30 4-22 20 6 30-30-16-30 16 6-30-22-20 30-4z" stroke-opacity=".8"/>
  <path d="M108 108h64v22h-42v42h-22zM292 292h-64v-22h42v-42h22z" stroke-opacity=".55"/>
  <path d="M74 326h72M254 74h72" stroke-opacity=".35"/>
</svg>""",
    "forest": """
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 400" fill="none" stroke="currentColor" stroke-width="1.2">
  <circle cx="200" cy="200" r="172" stroke-opacity=".4"/>
  <path d="M110 330V164M110 220l-34-30M110 250l36-34M290 330V176M290 230l32-26M290 262l-34-28M200 330V106M200 170l-42-38M200 194l46-40M200 218l-46-42M200 246l48-42" stroke-opacity=".75"/>
  <path d="M86 152c14-34 42-44 48-72 10 30 36 44 44 74M266 166c12-30 38-42 46-68 10 28 32 40 42 68M162 96c14-38 46-48 58-78 12 30 42 42 52 78" stroke-opacity=".6"/>
  <path d="M54 330h292M74 358h252" stroke-opacity=".5"/>
  <path d="M142 330v-34M258 330v-40" stroke-opacity=".4"/>
</svg>""",
    "north": """
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 400" fill="none" stroke="currentColor" stroke-width="1.2">
  <circle cx="200" cy="200" r="172" stroke-opacity=".4"/>
  <path d="M34 312 132 132l42 72 52-98 56 106 36-54 48 154z" stroke-opacity=".85"/>
  <path d="M132 132l-22 54 28-14 22 22M226 106l-26 66 32-16 26 30M282 158l-18 46 26-12 18 20M54 312h292" stroke-opacity=".55"/>
  <circle cx="308" cy="92" r="22" stroke-opacity=".65"/>
  <path d="M308 62v60M278 92h60M288 72l40 40M328 72l-40 40" stroke-opacity=".35"/>
  <path d="M92 72l8 18 18 4-14 10 4 20-16-10-16 10 4-20-14-10 18-4z" stroke-opacity=".55"/>
</svg>""",
    "tower": """
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 400" fill="none" stroke="currentColor" stroke-width="1.2">
  <circle cx="200" cy="200" r="172" stroke-opacity=".45"/>
  <path d="M176 336V88h48v248M168 88l32-34 32 34M176 126h48M176 176h48M176 226h48M176 276h48" stroke-opacity=".85"/>
  <circle cx="200" cy="332" r="112" stroke-opacity=".35"/>
  <circle cx="200" cy="332" r="144" stroke-dasharray="2 12" stroke-opacity=".35"/>
  <path d="M96 336h208M72 360h256M136 336V250h128v86" stroke-opacity=".55"/>
  <path d="M144 198l152 0M144 148l152 0" stroke-opacity=".25"/>
</svg>""",
    "haven": """
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 400" fill="none" stroke="currentColor" stroke-width="1.2">
  <circle cx="200" cy="200" r="172" stroke-opacity=".4"/>
  <path d="M34 286c42-34 72-34 108 0s66 34 108 0 72-34 116 0M34 318c42-34 72-34 108 0s66 34 108 0 72-34 116 0M34 350c42-34 72-34 108 0s66 34 108 0 72-34 116 0" stroke-opacity=".65"/>
  <path d="M200 82v168M200 118l76 86h-152zM200 84l86 86M200 84l-86 86M200 250v58" stroke-opacity=".85"/>
  <circle cx="200" cy="130" r="92" stroke-dasharray="3 10" stroke-opacity=".35"/>
  <path d="M88 230c28-28 56-40 86-40M226 190c30 0 58 12 86 40" stroke-opacity=".4"/>
</svg>""",
    "grove": """
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 400" fill="none" stroke="currentColor" stroke-width="1.2">
  <circle cx="200" cy="200" r="172" stroke-opacity=".4"/>
  <circle cx="200" cy="200" r="118" stroke-dasharray="3 11" stroke-opacity=".45"/>
  <path d="M200 330V142M200 190c-34-24-54-54-64-88M200 218c38-26 58-58 66-96M200 252c-38-20-62-50-74-86M200 276c40-18 66-46 78-82" stroke-opacity=".75"/>
  <path d="M120 120c26-32 58-44 84-44s58 12 84 44M86 284c34 30 70 46 114 46s80-16 114-46" stroke-opacity=".55"/>
  <circle cx="200" cy="330" r="38" stroke-opacity=".6"/>
  <circle cx="200" cy="330" r="20" stroke-opacity=".35"/>
</svg>""",
    "darkhill": """
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 400" fill="none" stroke="currentColor" stroke-width="1.2">
  <circle cx="200" cy="200" r="172" stroke-opacity=".4"/>
  <path d="M28 320C96 284 140 176 200 112c58 64 104 172 172 208" stroke-opacity=".85"/>
  <path d="M92 320c40-30 66-78 108-130 42 52 68 100 108 130" stroke-opacity=".55"/>
  <path d="M200 112V58M176 74l24-24 24 24M168 148l32-26 32 26" stroke-opacity=".75"/>
  <path d="M76 320h248M42 348h316" stroke-opacity=".45"/>
  <path d="M142 260h116M158 292h84" stroke-opacity=".35"/>
</svg>""",
}

FALLBACK_MOTIF = """
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 400" fill="none" stroke="currentColor" stroke-width="1.2">
  <circle cx="200" cy="200" r="172" stroke-opacity=".45"/>
  <circle cx="200" cy="200" r="118" stroke-dasharray="4 10" stroke-opacity=".45"/>
  <path d="M200 74 326 200 200 326 74 200zM200 118 282 200 200 282 118 200zM200 74v252M74 200h252" stroke-opacity=".6"/>
</svg>"""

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


def render(model: dict, template: str) -> str:
    esc = lambda value: html.escape(str(value), quote=True)
    palette = model["palette"]
    optional = []
    if model.get("location"):
        optional.append(f'<span>{esc(model["location"])}</span>')
    if model.get("domain"):
        optional.append(f'<span>{esc(model["domain"])}</span>')
    optional_html = "\n        ".join(optional)
    motif = MOTIFS.get(model.get("motif"), FALLBACK_MOTIF)
    replacements = {
        "{{NAME}}": esc(model["name"]),
        "{{ROLE}}": esc(model["role"]),
        "{{ROLE_RU}}": esc(model["role_ru"]),
        "{{COUNTRY}}": esc(model["country"]),
        "{{EPIGRAPH}}": esc(model["epigraph"]),
        "{{TAGLINE}}": esc(model["tagline"]),
        "{{MONOGRAM}}": esc(model["monogram"]),
        "{{STATUS}}": esc(model["status"]),
        "{{BG}}": palette["bg"],
        "{{SURFACE}}": palette["surface"],
        "{{SURFACE2}}": palette["surface2"],
        "{{ACCENT}}": palette["accent"],
        "{{ACCENT_SOFT}}": palette["accent_soft"],
        "{{SECONDARY}}": palette["secondary"],
        "{{INK}}": palette["ink"],
        "{{MUTED}}": palette["muted"],
        "{{MOTIF_SVG}}": motif,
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
        cards.append(f'''
      <a class="card" href="{esc(model['slug'])}/index.html" style="--bg:{palette['bg']};--surface:{palette['surface']};--surface2:{palette['surface2']};--accent:{palette['accent']};--accent-soft:{palette['accent_soft']};--secondary:{palette['secondary']};--ink:{palette['ink']};--muted:{palette['muted']}">
        <span class="card__mono" aria-hidden="true">{esc(model['monogram'])}</span>
        <span class="card__body">
          <span class="card__role">{esc(model['country'])} · {esc(model['role_ru'])}</span>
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
    .grid {{ max-width:1180px; margin:0 auto; display:grid; grid-template-columns:repeat(auto-fit,minmax(250px,1fr)); gap:14px; }}
    .card {{ display:flex; align-items:center; gap:16px; padding:18px; min-height:128px; text-decoration:none; color:var(--ink); background:var(--surface); border:1px solid var(--line); border-radius:16px; transition:border-color .15s ease, transform .15s ease; }}
    .card:hover {{ border-color:var(--accent); transform:translateY(-1px); }}
    .card__mono {{ display:grid; place-items:center; width:62px; height:62px; flex:none; border:1px solid var(--line); border-radius:16px; background:var(--surface2); color:var(--accent); font-family:"Iowan Old Style","Palatino Linotype",Palatino,Georgia,serif; font-size:26px; }}
    .card__body {{ display:grid; gap:4px; min-width:0; }}
    .card__role {{ color:var(--accent); font:600 10px/1.3 ui-monospace,SFMono-Regular,Menlo,monospace; letter-spacing:.12em; text-transform:uppercase; }}
    .card__name {{ font-size:24px; letter-spacing:-.03em; line-height:1.1; overflow-wrap:anywhere; }}
    .card__epigraph {{ color:var(--secondary); font-family:"Iowan Old Style","Palatino Linotype",Palatino,Georgia,serif; font-style:italic; font-size:14px; }}
  </style>
</head>
<body>
  <header>
    <p class="eyebrow">Avari Cluster · node stubs</p>
    <h1>Заглушки узлов</h1>
    <p>Один шаблон — индивидуальная палитра, монограмма и сюжет под имя каждого узла. Файлы статические, без внешних запросов и секретов.</p>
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
