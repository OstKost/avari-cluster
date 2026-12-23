"""Original vector icon and cinematic scene artwork for each node stub.

All artwork is original geometric/silhouette illustration. Icons share one
visual grammar (64x64 canvas, two-tone warm-ink + accent, bold shapes that read
as favicon). Scenes are 1200x700 layered SVG landscapes with atmospheric
gradients and depth. Palette tokens are substituted by generate.py.
"""

ICONS = {
    "watchtower": {
        "primary": """
  <path d="M27 53V22h10v31z" fill="{INK}"/>
  <path d="M23 22h18l-2-6H25z" fill="{INK}"/>
  <path d="M26 16h2v-5h-2zM32 16h2v-5h-2zM38 16h2v-5h-2z" fill="{INK}"/>
  <path d="M27 53h10" stroke="{ACCENT}" stroke-width="3"/>
""",
        "accent": """
  <path d="M32 9l3 7 8 1-6 5 2 8-7-4-7 4 2-8-6-5 8-1z" fill="{ACCENT}"/>
  <path d="M28 29h8M28 36h8M28 43h8" stroke="{BG}" stroke-width="2.2" opacity=".55"/>
""",
    },
    "valley": {
        "primary": """
  <path d="M7 52L23 25l8 13 7-17 19 31z" fill="{INK}"/>
  <path d="M23 25l-4 10 6-4M38 21l-5 11 7-5" fill="{ACCENT}"/>
""",
        "accent": """
  <path d="M20 52c5-8 8-16 8-25M31 52c5-8 8-16 8-26" stroke="{SECONDARY}" stroke-width="3" fill="none" opacity=".8"/>
  <path d="M8 55c7-4 12-4 19 0s12 4 19 0 12-4 19 0" stroke="{ACCENT}" stroke-width="2.6" fill="none"/>
  <path d="M46 15l2 4 4 .5-3 2.5 1 4-4-2-4 2 1-4-3-2.5 4-.5z" fill="{ACCENT}"/>
""",
    },
    "halls": {
        "primary": """
  <path d="M13 55V26c0-10 9-17 19-17s19 7 19 17v29H41V29c0-6-4-10-9-10s-9 4-9 10v26z" fill="{INK}"/>
  <path d="M27 55V36h10v19z" fill="{ACCENT}" opacity=".85"/>
""",
        "accent": """
  <path d="M19 55V28M45 55V28" stroke="{ACCENT}" stroke-width="2.6"/>
  <path d="M32 9v11M13 55h38M24 28h16" stroke="{ACCENT}" stroke-width="2.6"/>
  <path d="M32 38v12M29 43h6" stroke="{BG}" stroke-width="2"/>
""",
    },
    "blade": {
        "primary": """
  <path d="M14 50L48 12l5 7-9 9-8 1-1 8-9 9-8 1z" fill="{INK}"/>
  <path d="M19 55l12-7 4 4-12 7z" fill="{INK}"/>
""",
        "accent": """
  <path d="M22 44l22-22M29 51l22-22" stroke="{ACCENT}" stroke-width="2.6"/>
  <path d="M12 15l2.5 5.5 6 .8-4.5 4 1.4 6-5.4-3.1-5.4 3.1 1.4-6-4.5-4 6-.8z" fill="{ACCENT}"/>
  <path d="M44 44l8 8M47 40l8 8" stroke="{ACCENT}" stroke-width="3"/>
""",
    },
    "crossroads": {
        "primary": """
  <path d="M30 54V12h4v42z" fill="{INK}"/>
  <path d="M15 17h23l5 5-5 5H15z" fill="{ACCENT}"/>
  <path d="M49 30H26l-5 5 5 5h23z" fill="{INK}"/>
""",
        "accent": """
  <path d="M10 55c8-7 16-7 22 0s12 6 22 0" stroke="{ACCENT}" stroke-width="2.8" fill="none"/>
  <circle cx="32" cy="38" r="2.6" fill="{BG}"/>
  <path d="M32 8l3 4-3 3-3-3z" fill="{ACCENT}"/>
""",
    },
    "forest": {
        "primary": """
  <path d="M28 55V29h8v26z" fill="{INK}"/>
  <path d="M19 29c0-8 6-15 13-15s13 7 13 15c5-1 8 3 6 7-2 3-5 4-8 4H21c-4 0-7-2-8-5s1-6 6-6z" fill="{INK}"/>
  <path d="M28 55l-7 4M36 55l7 4" stroke="{INK}" stroke-width="3"/>
""",
        "accent": """
  <path d="M32 17v31M32 27l-7-6M32 34l8-7M32 42l-8-7" stroke="{ACCENT}" stroke-width="2.5" fill="none" opacity=".85"/>
  <circle cx="45" cy="22" r="2.4" fill="{ACCENT}"/><circle cx="18" cy="39" r="2.2" fill="{ACCENT}"/>
""",
    },
    "north": {
        "primary": """
  <path d="M6 54L20 26l8 13 7-17 11 20 6-9 12 21z" fill="{INK}"/>
""",
        "accent": """
  <path d="M20 26l-4 9 6-3M35 22l-4 10 6-4M52 33l-3 6 5-2" fill="{ACCENT}"/>
  <path d="M46 11a8 8 0 1 1-5-8 6.5 6.5 0 0 0 5 8z" fill="{ACCENT}"/>
  <path d="M11 55h43" stroke="{ACCENT}" stroke-width="2.5"/>
""",
    },
    "tower": {
        "primary": """
  <path d="M27 55V17h10v38z" fill="{INK}"/>
  <path d="M23 17h18l-3-6H26z" fill="{INK}"/>
  <path d="M31 11l-3-6M32 11l3-6" stroke="{INK}" stroke-width="2.6"/>
""",
        "accent": """
  <path d="M32 11v44M27 27h10M27 37h10M27 47h10" stroke="{ACCENT}" stroke-width="2.3"/>
  <ellipse cx="32" cy="49" rx="22" ry="8" fill="none" stroke="{ACCENT}" stroke-width="2.6"/>
  <ellipse cx="32" cy="49" rx="13" ry="4" fill="none" stroke="{ACCENT}" stroke-width="1.8" opacity=".7"/>
""",
    },
    "haven": {
        "primary": """
  <path d="M32 11v28M32 15l15 18H20z" fill="{INK}"/>
  <path d="M32 15l8 6-8 4-8-4z" fill="{ACCENT}" opacity=".85"/>
  <path d="M16 44h32l-6 8H22z" fill="{INK}"/>
""",
        "accent": """
  <path d="M10 55c7-5 12-5 19 0s12 5 19 0 9-4 16 0M17 61c6-4 10-4 15 0s9 4 15 0" stroke="{ACCENT}" stroke-width="2.7" fill="none"/>
  <path d="M39 8c4-2 7-2 10 0M12 24c4-3 8-4 12-4" stroke="{SECONDARY}" stroke-width="2.3" fill="none" opacity=".8"/>
""",
    },
    "grove": {
        "primary": """
  <path d="M28 56V30h8v26z" fill="{INK}"/>
  <path d="M18 30c0-9 6-17 14-17s14 8 14 17c4 2 4 8-2 9H20c-6-1-6-7-2-9z" fill="{INK}"/>
  <path d="M27 56l-6 4M37 56l6 4" stroke="{INK}" stroke-width="3"/>
""",
        "accent": """
  <path d="M32 18v35M32 29l-7-6M32 37l8-7" stroke="{ACCENT}" stroke-width="2.4" fill="none" opacity=".85"/>
  <circle cx="32" cy="53" r="7" fill="none" stroke="{ACCENT}" stroke-width="2.3"/>
  <circle cx="49" cy="25" r="2.2" fill="{ACCENT}"/><circle cx="15" cy="30" r="2" fill="{ACCENT}"/>
""",
    },
    "darkhill": {
        "primary": """
  <path d="M4 54c14-7 24-21 36-36 13 15 23 29 40 36z" fill="{INK}"/>
  <path d="M27 28l4 10 6-4 6 6 4-11 5 15-12 6-16 1-8-2z" fill="{ACCENT}" opacity=".9"/>
""",
        "accent": """
  <path d="M32 17V7M27 12l5-5 5 5M40 18V9M45 15l-5-6" stroke="{ACCENT}" stroke-width="2.3" fill="none"/>
  <path d="M9 56h46" stroke="{ACCENT}" stroke-width="2.4"/>
  <circle cx="49" cy="12" r="5" fill="none" stroke="{SECONDARY}" stroke-width="2.2" opacity=".8"/>
""",
    },
    "generic": {
        "primary": """
  <path d="M32 7L57 32 32 57 7 32z" fill="{INK}" opacity=".16"/>
  <path d="M32 15l17 17-17 17-17-17z" fill="{INK}"/>
""",
        "accent": """
  <path d="M32 7L57 32 32 57 7 32zM32 7v50M7 32h50" stroke="{ACCENT}" stroke-width="2.5" fill="none"/>
  <circle cx="32" cy="32" r="3.5" fill="{ACCENT}"/>
""",
    },
}

COMMON_DEFS = """
<linearGradient id="sky" x1="0" y1="0" x2="0" y2="1">
  <stop offset="0" stop-color="__BG__"/>
  <stop offset=".52" stop-color="__SURFACE__"/>
  <stop offset="1" stop-color="__SURFACE2__"/>
</linearGradient>
<linearGradient id="mist" x1="0" y1="0" x2="0" y2="1">
  <stop offset="0" stop-color="__SURFACE__" stop-opacity="0"/>
  <stop offset="1" stop-color="__SURFACE__" stop-opacity=".92"/>
</linearGradient>
<radialGradient id="glow" cx=".5" cy=".5" r=".5">
  <stop offset="0" stop-color="__ACCENT__" stop-opacity=".55"/>
  <stop offset=".45" stop-color="__ACCENT__" stop-opacity=".18"/>
  <stop offset="1" stop-color="__ACCENT__" stop-opacity="0"/>
</radialGradient>
<radialGradient id="coolglow" cx=".5" cy=".5" r=".5">
  <stop offset="0" stop-color="__SECONDARY__" stop-opacity=".38"/>
  <stop offset="1" stop-color="__SECONDARY__" stop-opacity="0"/>
</radialGradient>
<radialGradient id="vignette" cx=".5" cy=".48" r=".72">
  <stop offset=".55" stop-color="#000" stop-opacity="0"/>
  <stop offset="1" stop-color="#000" stop-opacity=".62"/>
</radialGradient>
<linearGradient id="water" x1="0" y1="0" x2="0" y2="1">
  <stop offset="0" stop-color="__SECONDARY__" stop-opacity=".28"/>
  <stop offset="1" stop-color="__BG__" stop-opacity=".9"/>
</linearGradient>
"""

STARS = '<g fill="__INK__" opacity=".55"><circle cx="120" cy="90" r="1.8"/><circle cx="230" cy="56" r="1.2"/><circle cx="350" cy="130" r="2"/><circle cx="470" cy="70" r="1.3"/><circle cx="590" cy="120" r="1.6"/><circle cx="710" cy="48" r="1.2"/><circle cx="840" cy="110" r="1.8"/><circle cx="1030" cy="70" r="1.4"/><circle cx="1120" cy="150" r="1.8"/><circle cx="180" cy="210" r="1"/><circle cx="670" cy="210" r="1.2"/><circle cx="980" cy="230" r="1"/></g>'

SCENES = {
    "watchtower": f"""
<defs>{COMMON_DEFS}</defs>
<rect width="1200" height="700" fill="url(#sky)"/>
{STARS}
<circle cx="900" cy="180" r="180" fill="url(#coolglow)"/>
<circle cx="900" cy="180" r="86" fill="__ACCENT__" opacity=".16"/>
<circle cx="900" cy="180" r="62" fill="__INK__" opacity=".07"/>
<path d="M0 380c160-60 300-70 460-20 170 53 330 46 520-10 80-22 160-32 220-12v362H0z" fill="__SURFACE2__" opacity=".65"/>
<path d="M0 450c220-80 420-80 640-10 180 58 360 46 560-20v280H0z" fill="__SURFACE__" opacity=".9"/>
<path d="M0 560c200-50 390-44 590 4 210 50 410 34 610-26v162H0z" fill="__BG__" opacity=".72"/>
<path d="M730 700V300h150v400z" fill="__SURFACE2__"/>
<path d="M730 300h150v-24H730zM700 276h210l-24-36H724zM760 240l28-56h34l28 56z" fill="__SURFACE2__"/>
<path d="M800 240V176M786 200h28M800 176l-12-18M800 176l12-18" stroke="__ACCENT__" stroke-width="4" fill="none" opacity=".8"/>
<path d="M758 350h30v54h-30zM822 350h30v54h-30zM758 450h30v54h-30zM822 450h30v54h-30z" fill="__ACCENT__" opacity=".7"/>
<rect x="786" y="332" width="58" height="72" rx="4" fill="__ACCENT__" opacity=".85"/>
<circle cx="815" cy="368" r="150" fill="url(#glow)"/>
<path d="M640 500h280v16H640zM660 516v184M900 516v184M680 530l20 170M880 530l-20 170" stroke="__SURFACE2__" stroke-width="8" fill="none"/>
<path d="M0 640c220-30 420-30 620 0s360 26 580-6v66H0z" fill="__BG__" opacity=".78"/>
<rect width="1200" height="700" fill="url(#vignette)"/>
""",
    "valley": f"""
<defs>{COMMON_DEFS}
<linearGradient id="sky2" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="__BG__"/><stop offset=".6" stop-color="__SURFACE2__"/><stop offset="1" stop-color="__SURFACE__"/></linearGradient>
<linearGradient id="fall" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="__SECONDARY__" stop-opacity=".85"/><stop offset=".7" stop-color="__INK__" stop-opacity=".28"/><stop offset="1" stop-color="__SECONDARY__" stop-opacity="0"/></linearGradient>
</defs>
<rect width="1200" height="700" fill="url(#sky2)"/>
<circle cx="950" cy="150" r="210" fill="url(#coolglow)"/>
<path d="M0 380 220 190l150 110 160-180 230 220 130-110 310 210v280H0z" fill="__SURFACE2__" opacity=".48"/>
<path d="M0 440 250 280l190 130 190-160 260 200 310-120v370H0z" fill="__SURFACE__" opacity=".9"/>
<path d="M250 280l-36 86 54-38M630 250l-46 104 64-48M990 340l-32 78 48-34" fill="__ACCENT__" opacity=".35"/>
<path d="M0 520c180-90 300-110 460-70 180 44 340 16 480-70 100-64 180-80 260-60v380H0z" fill="__SURFACE2__" opacity=".85"/>
<path d="M430 250c-20 90-18 180 8 270M500 230c22 86 20 190-6 290M575 255c-14 82-10 160 8 240" fill="url(#fall)"/>
<path d="M315 470h470M345 420h410" stroke="__ACCENT__" stroke-width="5" opacity=".5"/>
<path d="M315 470c0-92 68-160 160-160s160 68 160 160" fill="none" stroke="__ACCENT__" stroke-width="5" opacity=".55"/>
<path d="M360 470h30v70h-30zM410 470h30v70h-30zM490 470h30v70h-30zM540 470h30v70h-30zM590 470h30v70h-30zM640 470h30v70h-30z" fill="__SURFACE2__" stroke="__ACCENT__" stroke-width="2.5" opacity=".8"/>
<path d="M445 470l50-40 50 40" fill="__SURFACE2__" stroke="__ACCENT__" stroke-width="4" opacity=".85"/>
<g fill="__ACCENT__"><circle cx="445" cy="455" r="6"/><circle cx="545" cy="455" r="6"/><circle cx="600" cy="440" r="5"/></g>
<path d="M0 630c230-60 420-66 620-18 180 43 360 44 580-8v96H0z" fill="__BG__" opacity=".7"/>
<g fill="__SURFACE__"><path d="M70 620l34-100 34 100zM130 640l40-120 40 120zM1090 620l36-110 36 110zM1020 644l42-128 42 128z"/></g>
<rect width="1200" height="700" fill="url(#vignette)"/>
""",
    "halls": f"""
<defs>{COMMON_DEFS}
<radialGradient id="hallglow" cx=".5" cy=".54" r=".55"><stop offset="0" stop-color="__ACCENT__" stop-opacity=".7"/><stop offset=".45" stop-color="__ACCENT__" stop-opacity=".2"/><stop offset="1" stop-color="__ACCENT__" stop-opacity="0"/></radialGradient>
</defs>
<rect width="1200" height="700" fill="__BG__"/>
<path d="M0 700V170c0-100 270-160 600-160s600 60 600 160v530z" fill="__SURFACE__"/>
<path d="M120 700V260c0-74 214-122 480-122s480 48 480 122v440z" fill="__SURFACE2__" opacity=".9"/>
<path d="M270 700V330c0-64 148-110 330-110s330 46 330 110v370z" fill="__BG__" opacity=".72"/>
<path d="M0 700V240M95 700V200M190 700V260M1010 700V260M1105 700V200M1200 700V240" stroke="__SURFACE2__" stroke-width="34"/>
<path d="M120 250c0-50 90-90 240-105M1080 250c0-50-90-90-240-105" stroke="__ACCENT__" stroke-width="4" fill="none" opacity=".35"/>
<path d="M245 700V310c0-70 160-120 355-120s355 50 355 120v390z" fill="none" stroke="__ACCENT__" stroke-width="5" opacity=".5"/>
<path d="M340 700V350c0-50 118-88 260-88s260 38 260 88v350z" fill="__SURFACE__" opacity=".9"/>
<path d="M420 700V370c0-34 80-58 180-58s180 24 180 58v330z" fill="__BG__" opacity=".85"/>
<path d="M300 500c100-46 220-46 320 0 80 38 160 42 240 12" fill="none" stroke="__ACCENT__" stroke-width="8" opacity=".55"/>
<path d="M330 500c96-38 196-36 286 4" fill="none" stroke="__INK__" stroke-width="3" opacity=".35"/>
<path d="M600 700V430M520 700V470M680 700V470" stroke="__SURFACE2__" stroke-width="16"/>
<ellipse cx="600" cy="560" rx="220" ry="34" fill="__ACCENT__" opacity=".22"/>
<circle cx="600" cy="470" r="190" fill="url(#hallglow)"/>
<path d="M545 470l55-48 55 48M560 500h80" stroke="__ACCENT__" stroke-width="6" fill="none"/>
<g fill="__ACCENT__" opacity=".7"><circle cx="320" cy="330" r="5"/><circle cx="880" cy="330" r="5"/><circle cx="390" cy="290" r="3"/><circle cx="810" cy="290" r="3"/></g>
<path d="M0 640c260-40 440-40 600 0s340 36 600 0v60H0z" fill="__BG__" opacity=".75"/>
<rect width="1200" height="700" fill="url(#vignette)"/>
""",
    "blade": f"""
<defs>{COMMON_DEFS}
<linearGradient id="steel" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="__INK__"/><stop offset=".5" stop-color="__SECONDARY__"/><stop offset="1" stop-color="__MUTED__"/></linearGradient>
<linearGradient id="shaft" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="__ACCENT__"/><stop offset="1" stop-color="__SURFACE2__"/></linearGradient>
</defs>
<rect width="1200" height="700" fill="url(#sky)"/>
{STARS}
<circle cx="930" cy="180" r="260" fill="url(#coolglow)"/>
<circle cx="930" cy="180" r="44" fill="__INK__" opacity=".16"/>
<path d="M0 430c200-70 380-92 580-58 220 38 390 28 620-38v366H0z" fill="__SURFACE2__" opacity=".6"/>
<path d="M0 520c260-54 470-52 680-8 190 40 340 40 520-12v200H0z" fill="__SURFACE__" opacity=".95"/>
<path d="M0 610c280-40 500-36 700 2s340 36 500 2v86H0z" fill="__BG__" opacity=".8"/>
<g transform="rotate(-22 600 430)">
  <path d="M380 380h360l46 52-46 52H380z" fill="url(#steel)"/>
  <path d="M380 380l-96 18 46 34-46 34 96 18z" fill="url(#shaft)"/>
  <path d="M740 380l84 18-44 34 44 34-84 18z" fill="__MUTED__" opacity=".55"/>
  <path d="M506 380l16 104M560 380l8 104M620 380l-4 104M680 380l-12 104" stroke="__ACCENT__" stroke-width="4" opacity=".65"/>
  <path d="M430 432h290" stroke="__INK__" stroke-width="3" opacity=".5"/>
</g>
<path d="M620 230l8 17 19 3-14 13 4 19-17-10-17 10 4-19-14-13 19-3z" fill="__ACCENT__"/>
<circle cx="628" cy="255" r="80" fill="url(#glow)"/>
<g fill="__MUTED__" opacity=".55"><path d="M390 600l90-40 16 26-86 46z"/><path d="M760 540l66 26-14 26-64-28z"/><path d="M920 590l74-28 12 28-72 30z"/><circle cx="530" cy="590" r="8"/><circle cx="840" cy="610" r="7"/></g>
<path d="M250 590h340v94H250z" fill="__SURFACE2__" stroke="__ACCENT__" stroke-width="4"/>
<path d="M310 630h210M340 660h140" stroke="__MUTED__" stroke-width="4" opacity=".55"/>
<rect width="1200" height="700" fill="url(#vignette)"/>
""",
    "crossroads": f"""
<defs>{COMMON_DEFS}
<linearGradient id="dusk" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="__BG__"/><stop offset=".45" stop-color="__SURFACE2__"/><stop offset="1" stop-color="__SURFACE__"/></linearGradient>
</defs>
<rect width="1200" height="700" fill="url(#dusk)"/>
{STARS}
<circle cx="960" cy="170" r="230" fill="url(#glow)"/>
<path d="M0 410c180-84 330-98 520-54 200 46 360 46 660-36v380H0z" fill="__SURFACE2__" opacity=".55"/>
<path d="M0 500c180-54 340-58 520-22 180 36 350 28 680-40v262H0z" fill="__SURFACE__" opacity=".92"/>
<path d="M600 700c-30-90-18-170 40-250 34-46 70-82 118-112 18 76 18 142-8 202-24 58-66 110-84 160z" fill="__ACCENT__" opacity=".2"/>
<path d="M630 700c-18-80 0-150 54-226 26-38 52-64 86-86 10 62 2 118-22 168-24 52-62 98-78 144z" fill="__BG__" opacity=".62"/>
<path d="M760 560V360h230v200M730 360h290l-34-46H764zM780 398h46v62h-46zM858 398h46v62h-46zM934 398h40v62h-40zM820 330V240M884 330V210M952 330V250" fill="__SURFACE2__" stroke="__ACCENT__" stroke-width="4" opacity=".95"/>
<g fill="__ACCENT__" opacity=".85"><rect x="792" y="410" width="22" height="36"/><rect x="870" y="410" width="22" height="36"/><rect x="946" y="410" width="16" height="36"/><circle cx="828" cy="235" r="14"/><circle cx="892" cy="208" r="12"/><circle cx="958" cy="245" r="10"/></g>
<path d="M820 235c20-30 48-46 80-54M892 208c22-20 44-30 66-34" stroke="__MUTED__" stroke-width="4" fill="none" opacity=".4"/>
<path d="M285 700V470M235 490h104l20 22-20 22H235zM320 570h96l20 22-20 22h-96z" fill="__SURFACE2__" stroke="__ACCENT__" stroke-width="4" opacity=".85"/>
<path d="M270 470l30-24 30 24" fill="none" stroke="__ACCENT__" stroke-width="4"/>
<path d="M0 660c260-44 460-40 650 0s350 36 550-4v44H0z" fill="__BG__" opacity=".75"/>
<rect width="1200" height="700" fill="url(#vignette)"/>
""",
    "forest": f"""
<defs>{COMMON_DEFS}
<linearGradient id="beam" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="__ACCENT__" stop-opacity=".28"/><stop offset="1" stop-color="__ACCENT__" stop-opacity="0"/></linearGradient>
<linearGradient id="fog" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="__SECONDARY__" stop-opacity="0"/><stop offset="1" stop-color="__SECONDARY__" stop-opacity=".14"/></linearGradient>
</defs>
<rect width="1200" height="700" fill="url(#sky)"/>
<circle cx="760" cy="120" r="300" fill="url(#coolglow)"/>
<path d="M0 700V190c140-80 280-110 430-60 150-90 320-90 470 0 120-40 220-30 300 20v550z" fill="__SURFACE2__" opacity=".42"/>
<path d="M60 700V220M250 700V160M520 700V120M780 700V180M1040 700V240" stroke="__SURFACE__" stroke-width="72" opacity=".9"/>
<path d="M60 240c-90-10-170 60-170 150 0 90 80 160 170 160s170-70 170-160c0-90-80-160-170-150zM250 180c-120-20-220 70-220 180 0 120 100 210 220 210s220-90 220-210c0-110-100-200-220-180zM520 140c-130-20-240 80-240 200 0 130 110 230 240 230s240-100 240-230c0-120-110-220-240-200zM780 200c-115-20-210 70-210 190 0 120 95 210 210 210s210-90 210-210c0-120-95-210-210-190zM1040 260c-90-10-170 60-170 150 0 90 80 160 170 160s170-70 170-160c0-90-80-160-170-150z" fill="__SURFACE__" opacity=".94"/>
<path d="M760 0 220 700h150L910 0zM1030 0 570 700h110L1140 0z" fill="url(#beam)"/>
<path d="M0 700V520c180-60 340-50 500 0s360 40 700-50v230z" fill="__BG__" opacity=".7"/>
<path d="M0 560c260-60 470-50 670 0s340 50 530 0v140H0z" fill="__SURFACE__" opacity=".55"/>
<path d="M300 700c90-70 180-110 320-130 140 20 240 60 330 130z" fill="__BG__" opacity=".58"/>
<g fill="__SECONDARY__" opacity=".55"><circle cx="430" cy="360" r="4"/><circle cx="560" cy="300" r="3"/><circle cx="680" cy="380" r="4"/><circle cx="860" cy="330" r="3"/><circle cx="950" cy="420" r="4"/><circle cx="350" cy="460" r="3"/></g>
<rect width="1200" height="700" fill="url(#fog)"/>
<rect width="1200" height="700" fill="url(#vignette)"/>
""",
    "north": f"""
<defs>{COMMON_DEFS}
<linearGradient id="aurora" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="__SECONDARY__" stop-opacity=".22"/><stop offset=".5" stop-color="__ACCENT__" stop-opacity=".16"/><stop offset="1" stop-color="__SECONDARY__" stop-opacity="0"/></linearGradient>
</defs>
<rect width="1200" height="700" fill="url(#sky)"/>
{STARS}
<circle cx="920" cy="160" r="200" fill="url(#coolglow)"/>
<circle cx="920" cy="160" r="78" fill="__INK__" opacity=".12"/>
<circle cx="928" cy="152" r="70" fill="__SURFACE__" opacity=".9"/>
<path d="M0 300c180-120 340-170 520-130 170 36 320 88 680 40v200H0z" fill="url(#aurora)"/>
<path d="M0 700V440l180-220 130 130 130-240 190 220 130-170 190 230 160-140 100 190v260z" fill="__SURFACE2__" opacity=".72"/>
<path d="M0 700V520l220-170 170 110 160-180 190 180 170-100 160 130 130-100v310z" fill="__SURFACE__" opacity=".96"/>
<path d="M180 220l-34 104 52-42M440 110l-48 134 66-54M630 160l-40 110 56-42M930 330l-32 84 46-32" fill="none" stroke="__SECONDARY__" stroke-width="6" opacity=".55"/>
<path d="M730 520V380h120v140M710 380h160l-24-38H734zM730 380l26-62h68l26 62M790 318V250M760 272h64M730 430h120M730 470h120" fill="__SURFACE2__" stroke="__ACCENT__" stroke-width="4.5" opacity=".92"/>
<path d="M760 250l-24-32M790 250l24-32M776 270l-20 22" stroke="__ACCENT__" stroke-width="4" fill="none" opacity=".65"/>
<path d="M0 650c260-44 470-40 680 0 180 34 340 30 520-6v56H0z" fill="__BG__" opacity=".68"/>
<path d="M0 610c180-22 340-18 500 12 200 38 420 30 700-14" fill="none" stroke="__SECONDARY__" stroke-width="5" opacity=".25"/>
<rect width="1200" height="700" fill="url(#vignette)"/>
""",
    "tower": f"""
<defs>{COMMON_DEFS}
<radialGradient id="ember" cx=".5" cy=".5" r=".5"><stop offset="0" stop-color="__ACCENT__" stop-opacity=".5"/><stop offset="1" stop-color="__ACCENT__" stop-opacity="0"/></radialGradient>
</defs>
<rect width="1200" height="700" fill="url(#sky)"/>
<circle cx="820" cy="260" r="360" fill="url(#ember)"/>
<path d="M0 350c160-40 320-60 480-40 200 26 380 20 720-70v460H0z" fill="__SURFACE2__" opacity=".55"/>
<path d="M0 460c220-70 440-80 660-20 190 50 360 40 540-22v282H0z" fill="__SURFACE__" opacity=".9"/>
<path d="M0 560c260-50 480-40 680 4 180 40 330 34 520-10v146H0z" fill="__BG__" opacity=".78"/>
<path d="M560 610V250h150v360M530 250h210l-34-64h-142zM560 250l42-96h66l42 96M605 154V64M560 330h150M560 410h150M560 490h150M560 560h150" fill="__SURFACE2__" stroke="__ACCENT__" stroke-width="5" opacity=".97"/>
<path d="M573 176l-48-54 52 26zM690 176l48-54-52 26zM635 64l-34-38M635 64l34-38" fill="none" stroke="__ACCENT__" stroke-width="5" opacity=".72"/>
<ellipse cx="635" cy="610" rx="390" ry="66" fill="none" stroke="__ACCENT__" stroke-width="8" opacity=".5"/>
<ellipse cx="635" cy="610" rx="285" ry="42" fill="none" stroke="__ACCENT__" stroke-width="5" opacity=".32"/>
<path d="M300 610 470 530M970 610 800 530" stroke="__SURFACE2__" stroke-width="34"/>
<rect x="590" y="300" width="90" height="110" rx="4" fill="__ACCENT__" opacity=".35"/>
<g fill="__ACCENT__" opacity=".65"><circle cx="270" cy="470" r="7"/><circle cx="340" cy="420" r="4"/><circle cx="900" cy="450" r="6"/><circle cx="980" cy="380" r="4"/><circle cx="840" cy="330" r="3"/><circle cx="430" cy="350" r="3"/></g>
<g fill="__INK__" opacity=".35"><circle cx="420" cy="520" r="4"/><circle cx="760" cy="480" r="5"/><circle cx="1040" cy="520" r="4"/></g>
<rect width="1200" height="700" fill="url(#vignette)"/>
""",
    "haven": f"""
<defs>{COMMON_DEFS}
<linearGradient id="dawn" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="__BG__"/><stop offset=".42" stop-color="__SURFACE2__"/><stop offset=".62" stop-color="__SURFACE__"/></linearGradient>
</defs>
<rect width="1200" height="700" fill="url(#dawn)"/>
<circle cx="900" cy="210" r="250" fill="url(#glow)"/>
<circle cx="900" cy="210" r="72" fill="__ACCENT__" opacity=".22"/>
<path d="M0 400c180-40 330-44 500-10 190 38 350 40 700-20v330H0z" fill="__SURFACE2__" opacity=".45"/>
<path d="M0 460h1200v240H0z" fill="url(#water)"/>
<path d="M0 470c150-28 290-28 450 0s310 26 500 0 180-16 250-4" fill="none" stroke="__SECONDARY__" stroke-width="3" opacity=".5"/>
<path d="M0 520c150 26 300 26 450 0s300-26 480 0 190 18 270 6M0 570c170 24 330 24 500 0s300-22 460 0 170 14 240 8M0 630c170 22 340 22 510 0s290-18 450 0 170 10 240 6" fill="none" stroke="__SECONDARY__" stroke-width="5" opacity=".22"/>
<path d="M560 460V190M560 208l205 196H560zM560 222l120 56-120 64-120-64z" fill="__SURFACE2__" stroke="__ACCENT__" stroke-width="5" opacity=".95"/>
<path d="M560 196l96 78-96 54-96-54z" fill="__ACCENT__" opacity=".15"/>
<path d="M420 460h290l-44 62H464z" fill="__SURFACE2__" stroke="__ACCENT__" stroke-width="5"/>
<path d="M560 190V130M560 130l42 20-42 20" stroke="__ACCENT__" stroke-width="4" fill="none"/>
<path d="M180 460h150v96H180zM220 420h70v40h-70zM850 420h190v136H850zM920 370h50v50h-50z" fill="__SURFACE2__" stroke="__MUTED__" stroke-width="4" opacity=".7"/>
<path d="M90 300c90-60 190-80 290-78M780 280c70-28 140-30 210-10" fill="none" stroke="__SECONDARY__" stroke-width="5" opacity=".32"/>
<g fill="__INK__" opacity=".4"><path d="M330 250c8-8 18-8 26 0 8-8 18-8 26 0-8 2-18 2-26 0-8 2-18 2-26 0z"/><path d="M410 220c6-6 14-6 20 0 6-6 14-6 20 0-6 2-14 2-20 0-6 2-14 2-20 0z"/></g>
<rect width="1200" height="700" fill="url(#vignette)"/>
""",
    "grove": f"""
<defs>{COMMON_DEFS}
<linearGradient id="beam2" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="__ACCENT__" stop-opacity=".25"/><stop offset="1" stop-color="__ACCENT__" stop-opacity="0"/></linearGradient>
</defs>
<rect width="1200" height="700" fill="url(#sky)"/>
<circle cx="720" cy="130" r="320" fill="url(#coolglow)"/>
<path d="M0 700V210c150-120 300-130 450 0 150-140 330-140 480 0 100-70 190-70 270 10v480z" fill="__SURFACE__" opacity=".72"/>
<path d="M90 700V250M380 700V180M760 700V200M1080 700V270" stroke="__SURFACE2__" stroke-width="78" opacity=".95"/>
<path d="M90 260c-100 0-180 80-180 170 0 100 80 170 180 170s180-70 180-170c0-90-80-170-180-170zM380 180c-140 0-250 110-250 240 0 140 110 240 250 240s250-100 250-240c0-130-110-240-250-240zM760 210c-120 0-215 90-215 210 0 120 95 210 215 210s215-90 215-210c0-120-95-210-215-210zM1080 280c-90 0-160 70-160 160 0 90 70 160 160 160s160-70 160-160c0-90-70-160-160-160z" fill="__SURFACE2__" opacity=".86"/>
<path d="M640 0 230 700h140L790 0zM900 0 610 700h100L980 0z" fill="url(#beam2)"/>
<path d="M0 700V540c220-50 400-40 590 0s360 40 610-24v184z" fill="__BG__" opacity=".68"/>
<ellipse cx="600" cy="590" rx="230" ry="52" fill="none" stroke="__ACCENT__" stroke-width="6" opacity=".5"/>
<g fill="__SURFACE2__" stroke="__ACCENT__" stroke-width="3" opacity=".9"><rect x="430" y="500" width="34" height="110" rx="10"/><rect x="520" y="470" width="40" height="140" rx="12"/><rect x="640" y="480" width="36" height="130" rx="10"/><rect x="735" y="510" width="32" height="100" rx="10"/></g>
<g fill="__SECONDARY__" opacity=".65"><circle cx="480" cy="400" r="4"/><circle cx="590" cy="360" r="3"/><circle cx="690" cy="420" r="4"/><circle cx="820" cy="350" r="3"/><circle cx="300" cy="450" r="3"/><circle cx="950" cy="440" r="4"/></g>
<rect width="1200" height="700" fill="url(#vignette)"/>
""",
    "darkhill": f"""
<defs>{COMMON_DEFS}
<linearGradient id="darkmist" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="__SECONDARY__" stop-opacity=".16"/><stop offset="1" stop-color="__BG__" stop-opacity=".2"/></linearGradient>
</defs>
<rect width="1200" height="700" fill="url(#sky)"/>
{STARS}
<circle cx="930" cy="150" r="200" fill="url(#coolglow)"/>
<circle cx="930" cy="150" r="60" fill="__SECONDARY__" opacity=".16"/>
<path d="M0 700V380c160-40 280-90 390-170 120 90 250 142 450 162 130 14 250 36 360 82v246z" fill="__SURFACE2__" opacity=".45"/>
<path d="M0 700V470c220-44 380-100 520-200 140 100 300 160 680 180v250z" fill="__SURFACE__" opacity=".95"/>
<path d="M430 500 505 300l28 76 28-112 34 100 24-66 30 116 28-80 24 70 38-42 38 138z" fill="__SURFACE2__" stroke="__ACCENT__" stroke-width="5" opacity=".95"/>
<path d="M505 300V230M540 376V290M575 264V170M606 354V240M630 300V220M670 330V260M708 360V300" stroke="__ACCENT__" stroke-width="4.5" opacity=".55"/>
<path d="M0 620c220-36 420-30 600 0s340 28 600-20v100H0z" fill="__BG__" opacity=".78"/>
<path d="M0 660c160-66 260-120 330-200M1200 660c-150-66-230-120-300-200" fill="none" stroke="__SURFACE__" stroke-width="26" opacity=".7"/>
<g fill="__SECONDARY__" opacity=".35"><circle cx="250" cy="260" r="4"/><circle cx="330" cy="330" r="3"/><circle cx="900" cy="260" r="4"/><circle cx="1010" cy="320" r="3"/><circle cx="780" cy="200" r="2.5"/></g>
<path d="M0 700V560c200-30 380-24 540 8 180 36 400 26 660-20v152z" fill="url(#darkmist)"/>
<rect width="1200" height="700" fill="url(#vignette)"/>
""",
    "generic": f"""
<defs>{COMMON_DEFS}</defs>
<rect width="1200" height="700" fill="url(#sky)"/>
{STARS}
<circle cx="880" cy="180" r="240" fill="url(#coolglow)"/>
<path d="M0 700V430l240-170 190 130 180-210 220 230 190-140 180 180v250z" fill="__SURFACE2__" opacity=".72"/>
<path d="M0 700V530l300-150 240 130 260-180 200 150 200-100v320z" fill="__SURFACE__" opacity=".92"/>
<path d="M600 90l260 260-260 260-260-260z" fill="none" stroke="__ACCENT__" stroke-width="7" opacity=".35"/>
<path d="M600 150l200 200-200 200-200-200z" fill="none" stroke="__ACCENT__" stroke-width="3" opacity=".25"/>
<path d="M0 650c260-44 470-40 650 0s350 34 550-6v56H0z" fill="__BG__" opacity=".75"/>
<rect width="1200" height="700" fill="url(#vignette)"/>
""",
}
