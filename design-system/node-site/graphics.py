"""Original vector icon and scene artwork for each node stub.

All shapes are simple original geometric/silhouette drawings. Inline pages use
``currentColor`` for icons and CSS custom properties for scenes so each node's
palette drives the final colours. No external artwork is embedded.
"""

ICONS = {
    "watchtower": """
  <path d="M26 56V19h12v37" fill="currentColor" fill-opacity=".12"/>
  <path d="M26 19h12M24 19l3-6h10l3 6M30 13V7M30 7l3-3M32 56h14"/>
  <path d="M29 27h6M29 35h6M29 43h6" stroke-opacity=".75"/>
  <path d="M47 18l3 6 6 1-4 5 1 7-6-3-6 3 1-7-4-5 6-1z" fill="currentColor" fill-opacity=".22"/>
""",
    "valley": """
  <path d="M6 54 22 28l9 12 8-19 14 22 9-10 10 21z" fill="currentColor" fill-opacity=".12"/>
  <path d="M6 54 22 28l9 12 8-19 14 22 9-10 10 21M15 54c6-7 10-7 15-2s10 5 16 0 11-5 17 0M22 28l-4 9 6-3"/>
  <path d="M39 34v-8M39 26c4 0 7 2 7 6M43 17l2 4 4 1-3 3 1 5-4-2-4 2 1-5-3-3 4-1z" stroke-opacity=".8"/>
""",
    "halls": """
  <path d="M10 56V24c0-9 10-16 22-16s22 7 22 16v32" fill="currentColor" fill-opacity=".08"/>
  <path d="M10 56V24c0-9 10-16 22-16s22 7 22 16v32M18 56V27c0-6 6-11 14-11s14 5 14 11v29"/>
  <path d="M24 56V34c0-4 3-7 8-7s8 3 8 7v22M26 56V44h12v12M32 17v10M10 56h44"/>
  <path d="M22 26h20" stroke-opacity=".65"/>
""",
    "blade": """
  <path d="M14 54 50 14l4 7-8 8-5 1-1 5-8 8-5 1-1 5-8 5z" fill="currentColor" fill-opacity=".14"/>
  <path d="M14 54 50 14l4 7-8 8-5 1-1 5-8 8-5 1-1 5-8 5M22 46l20-20M26 50l27-27"/>
  <path d="M12 20l3 6 6 1-4 5 1 7-6-3-6 3 1-7-4-5 6-1z" fill="currentColor" fill-opacity=".28"/>
  <path d="M45 42l7 7M49 38l7 7" stroke-opacity=".75"/>
""",
    "crossroads": """
  <path d="M32 8v44M20 22h24" stroke-width="3"/>
  <path d="M20 14h14l5 4-5 4H20zM44 28H30l-5 4 5 4h14z" fill="currentColor" fill-opacity=".18"/>
  <path d="M8 56c8-8 16-8 24 0s16 8 24 0M32 52V36M25 42h14" stroke-opacity=".75"/>
  <circle cx="32" cy="36" r="3" fill="currentColor"/>
""",
    "forest": """
  <path d="M32 58V24M32 38l-9-8M32 44l10-9M32 30l-6-7M32 30l7-8" stroke-width="3"/>
  <path d="M21 20c2-7 8-11 11-11s9 4 11 11c3-2 6 1 5 4-1 4-5 5-8 5H24c-4 0-7-2-7-5s2-4 4-4z" fill="currentColor" fill-opacity=".16"/>
  <path d="M26 56v-6M38 56v-7M22 58h20" stroke-opacity=".75"/>
  <path d="M14 12l2 4 4 1-3 3 1 4-4-2-4 2 1-4-3-3 4-1z" stroke-opacity=".5"/>
""",
    "north": """
  <path d="M5 55 20 27l8 13 7-18 11 20 7-11 12 24z" fill="currentColor" fill-opacity=".12"/>
  <path d="M5 55 20 27l8 13 7-18 11 20 7-11 12 24M20 27l-3 8 5-2M35 22l-4 9 5-3M46 31l-3 6 4-2M12 55h46"/>
  <path d="M49 15l2 4 4 1-3 3 1 4-4-2-4 2 1-4-3-3 4-1z" fill="currentColor" fill-opacity=".25"/>
  <path d="M16 15v8M12 19h8" stroke-opacity=".6"/>
""",
    "tower": """
  <path d="M27 57V18h10v39" fill="currentColor" fill-opacity=".14"/>
  <path d="M27 18h10M24 18l4-7h8l4 7M29 15l3-7 3 7M27 28h10M27 38h10M27 48h10M12 57h40"/>
  <path d="M12 57c0-7 9-12 20-12s20 5 20 12M17 45c3-5 8-8 15-8s12 3 15 8" stroke-opacity=".7"/>
  <path d="M49 24a8 8 0 1 1-6-7" stroke-opacity=".75"/>
""",
    "haven": """
  <path d="M32 12v26M32 16l13 14H19zM32 13l8 5-8 4-8-4z" fill="currentColor" fill-opacity=".15"/>
  <path d="M32 12v26M32 16l13 14H19zM32 13l8 5-8 4-8-4M8 57c7-6 12-6 19 0s12 6 19 0 12-6 22 0" stroke-width="2.6"/>
  <path d="M10 51h44M18 58h28" stroke-opacity=".65"/>
  <path d="M14 20c5-3 9-4 14-4M36 10c4-2 8-2 11 0" stroke-opacity=".5"/>
""",
    "grove": """
  <path d="M32 58V27M32 39c-9-6-13-13-15-21M32 44c10-6 15-13 17-22M32 50c-9-4-14-9-18-16" stroke-width="3"/>
  <path d="M14 26c4-11 14-17 18-17s14 6 18 17c3 3 1 8-4 9H18c-5-1-7-6-4-9z" fill="currentColor" fill-opacity=".14"/>
  <circle cx="32" cy="56" r="6" stroke-opacity=".75"/>
  <path d="M18 58h28" stroke-opacity=".6"/>
""",
    "darkhill": """
  <path d="M4 55c16-8 25-24 38-38 14 14 24 30 40 38z" fill="currentColor" fill-opacity=".12"/>
  <path d="M4 55c16-8 25-24 38-38 14 14 24 30 40 38M18 55c9-6 16-16 24-28 8 12 15 22 24 28"/>
  <path d="M32 17V7M26 11l6-5 6 5M24 25l8-7 8 7" stroke-width="2.4"/>
  <path d="M10 58h44" stroke-opacity=".65"/>
""",
    "generic": """
  <path d="M32 7 57 32 32 57 7 32z" fill="currentColor" fill-opacity=".10"/>
  <path d="M32 7 57 32 32 57 7 32zM32 18l14 14-14 14-14-14zM32 7v50M7 32h50" stroke-opacity=".85"/>
  <circle cx="32" cy="32" r="4" fill="currentColor"/>
""",
}

# Each scene is 1200x700 and uses CSS custom properties from the page palette.
SCENES = {
    "watchtower": """
<rect width="1200" height="700" fill="var(--bg)"/>
<circle cx="920" cy="130" r="86" fill="var(--accent)" opacity=".10"/>
<path d="M0 520c180-90 330-110 520-60s360 70 680-30v270H0z" fill="var(--surface2)" opacity=".85"/>
<path d="M0 600c230-90 420-70 640-20 220 49 390 30 560-30v150H0z" fill="var(--surface)" opacity=".9"/>
<path d="M760 700V360h120v340M740 360h160l-20-38H760zM740 360l30-60h60l30 60M800 322v-32h0M760 420h120M760 480h120M760 540h120" fill="var(--surface2)" stroke="var(--accent)" stroke-width="4" opacity=".95"/>
<rect x="772" y="392" width="28" height="44" rx="3" fill="var(--accent)" opacity=".8"/>
<circle cx="786" cy="414" r="40" fill="var(--accent)" opacity=".10"/>
<path d="M0 650c260-50 500-50 700 0s330 30 500 0v50H0z" fill="var(--bg)" opacity=".7"/>
<g fill="var(--ink)" opacity=".5"><circle cx="160" cy="120" r="2"/><circle cx="280" cy="80" r="1.5"/><circle cx="430" cy="160" r="2"/><circle cx="600" cy="90" r="1.5"/><circle cx="1040" cy="190" r="2"/><circle cx="1100" cy="80" r="1.5"/></g>
""",
    "valley": """
<rect width="1200" height="700" fill="var(--bg)"/>
<path d="M0 700V260l220-150 170 130 150-190 210 230 160-110 290 230v300z" fill="var(--surface2)" opacity=".78"/>
<path d="M0 700V360l260-160 210 150 170-150 240 190 320-100v410z" fill="var(--surface)" opacity=".92"/>
<path d="M470 300c-12 70-12 140 4 210M540 280c14 70 14 150-4 230M610 310c-10 64-8 128 6 190" fill="none" stroke="var(--secondary)" stroke-width="7" opacity=".5"/>
<path d="M330 470h420M360 430h360" stroke="var(--accent)" stroke-width="5" opacity=".7"/>
<path d="M330 470c0-80 60-140 140-140s150 60 150 140" fill="none" stroke="var(--accent)" stroke-width="5" opacity=".55"/>
<path d="M390 700V540c0-40 36-70 90-70s90 30 90 70v160z" fill="var(--surface2)" stroke="var(--accent)" stroke-width="4" opacity=".85"/>
<path d="M0 640c220-50 400-40 600 0s380 40 600-10v70H0z" fill="var(--bg)" opacity=".65"/>
<g fill="var(--accent)" opacity=".55"><circle cx="520" cy="470" r="7"/><circle cx="600" cy="480" r="6"/><circle cx="680" cy="468" r="7"/></g>
""",
    "halls": """
<rect width="1200" height="700" fill="var(--bg)"/>
<path d="M0 700V220c0-110 270-180 600-180s600 70 600 180v480z" fill="var(--surface)" opacity=".9"/>
<path d="M160 700V270c0-74 198-126 440-126s440 52 440 126v430z" fill="var(--surface2)" opacity=".75"/>
<path d="M290 700V330c0-62 138-108 310-108s310 46 310 108v370z" fill="var(--bg)" opacity=".65"/>
<path d="M260 700V280M430 700V220M600 700V190M770 700V220M940 700V280" stroke="var(--accent)" stroke-width="7" opacity=".38"/>
<path d="M430 700V250h340v450" fill="none" stroke="var(--accent)" stroke-width="5" opacity=".65"/>
<ellipse cx="600" cy="520" rx="140" ry="24" fill="var(--accent)" opacity=".28"/>
<path d="M430 470h340M470 470v-45M730 470v-45M500 470v-32M700 470v-32"/>
<path d="M520 560l80-70 80 70M540 590h120" fill="none" stroke="var(--accent)" stroke-width="5" opacity=".7"/>
<circle cx="600" cy="430" r="34" fill="var(--accent)" opacity=".35"/>
<path d="M0 660c240-30 420-30 600 0s360 30 600 0v40H0z" fill="var(--bg)" opacity=".75"/>
""",
    "blade": """
<rect width="1200" height="700" fill="var(--bg)"/>
<path d="M0 520c240-80 480-110 710-50s330 90 490 40v190H0z" fill="var(--surface2)" opacity=".8"/>
<path d="M0 610c310-80 580-80 790-10 170 56 280 50 410 10v90H0z" fill="var(--surface)" opacity=".9"/>
<path d="M430 500 760 180l58 72-130 130-66 12-14 66-128 128-66 12-14 66-94 42z" fill="var(--surface)" stroke="var(--accent)" stroke-width="7" opacity=".9"/>
<path d="M520 440 660 300M610 560 720 450" stroke="var(--secondary)" stroke-width="6" opacity=".55"/>
<path d="M360 540 470 430M470 600l90-90M760 530l70 70M810 490l70 70" stroke="var(--muted)" stroke-width="5" opacity=".55"/>
<path d="M950 170l12 26 28 4-20 20 5 28-25-14-25 14 5-28-20-20 28-4z" fill="var(--accent)" opacity=".75"/>
<circle cx="950" cy="200" r="70" fill="var(--accent)" opacity=".08"/>
<rect x="250" y="560" width="280" height="70" rx="10" fill="var(--surface2)" stroke="var(--accent)" stroke-width="4" opacity=".85"/>
<path d="M290 610h200M330 640h120" stroke="var(--muted)" stroke-width="4" opacity=".5"/>
""",
    "crossroads": """
<rect width="1200" height="700" fill="var(--bg)"/>
<circle cx="1000" cy="150" r="110" fill="var(--accent)" opacity=".10"/>
<path d="M0 520c200-80 360-90 560-40s350 55 640-20v240H0z" fill="var(--surface2)" opacity=".78"/>
<path d="M0 600c170-40 320-40 480 0s360 50 720-10v110H0z" fill="var(--surface)" opacity=".92"/>
<path d="M420 700c60-80 100-170 120-270 12 100 50 190 120 270z" fill="var(--accent)" opacity=".18"/>
<path d="M470 700c55-80 85-160 100-250 20 90 55 170 105 250z" fill="var(--bg)" opacity=".55"/>
<path d="M820 700V390h190v310M800 390h230l-30-48H830zM840 430h50v60h-50zM930 430h50v60h-50zM840 520h50v60h-50zM930 520h50v60h-50zM900 340V250M870 280h60" fill="var(--surface2)" stroke="var(--accent)" stroke-width="4" opacity=".95"/>
<rect x="850" y="440" width="30" height="40" fill="var(--accent)" opacity=".65"/>
<rect x="940" y="440" width="30" height="40" fill="var(--accent)" opacity=".6"/>
<path d="M250 470v180M210 490h80l18 20-18 20h-80zM290 560h80l18 20-18 20h-80z" fill="var(--surface2)" stroke="var(--accent)" stroke-width="4" opacity=".8"/>
<g fill="var(--accent)" opacity=".55"><circle cx="910" cy="390" r="6"/><circle cx="980" cy="390" r="6"/></g>
""",
    "forest": """
<rect width="1200" height="700" fill="var(--bg)"/>
<path d="M0 700V240c160-100 300-100 460 0 160-120 320-120 470 0 110-70 200-70 270 0v460z" fill="var(--surface)" opacity=".7"/>
<path d="M80 700V230M270 700V170M620 700V110M900 700V190M1090 700V260" stroke="var(--surface2)" stroke-width="54" opacity=".9"/>
<path d="M80 250c-90 0-150 60-150 150 0 80 70 140 150 140s150-60 150-140c0-90-60-150-150-150zM270 180c-100 0-170 70-170 170 0 90 80 160 170 160s170-70 170-160c0-100-70-170-170-170zM620 120c-130 0-220 90-220 210 0 120 90 210 220 210s220-90 220-210c0-120-90-210-220-210zM900 200c-110 0-190 80-190 190 0 100 80 180 190 180s190-80 190-180c0-110-80-190-190-190zM1090 270c-80 0-140 60-140 140 0 80 60 140 140 140s140-60 140-140c0-80-60-140-140-140z" fill="var(--surface2)" opacity=".8"/>
<path d="M680 0 260 700h120L700 0zM960 0 700 700h80L1010 0z" fill="var(--accent)" opacity=".12"/>
<path d="M0 640c210-40 390-40 600 0s390 40 600 0v60H0z" fill="var(--bg)" opacity=".75"/>
<g fill="var(--secondary)" opacity=".55"><circle cx="420" cy="320" r="5"/><circle cx="510" cy="260" r="4"/><circle cx="740" cy="360" r="5"/><circle cx="820" cy="260" r="4"/></g>
""",
    "north": """
<rect width="1200" height="700" fill="var(--bg)"/>
<circle cx="940" cy="150" r="92" fill="var(--secondary)" opacity=".18"/>
<circle cx="940" cy="150" r="64" fill="var(--surface)" opacity=".9"/>
<path d="M0 700V430l180-220 130 150 120-240 190 220 130-170 190 230 160-130 100 180v250z" fill="var(--surface2)" opacity=".75"/>
<path d="M0 700V500l220-160 170 110 160-180 190 180 170-100 160 130 130-90v310z" fill="var(--surface)" opacity=".95"/>
<path d="M180 210l-28 94 46-34M430 120l-42 120 58-48M620 170l-36 104 50-38M930 330l-30 80 44-30" fill="none" stroke="var(--secondary)" stroke-width="6" opacity=".55"/>
<path d="M700 520V390h110v130M680 390h150l-20-36H700zM700 390l25-56h60l25 56M755 334V270M730 290h50M700 440h110" fill="var(--surface2)" stroke="var(--accent)" stroke-width="4" opacity=".9"/>
<path d="M0 650c240-40 430-40 610 0s360 35 590 0v50H0z" fill="var(--bg)" opacity=".65"/>
<g fill="var(--ink)" opacity=".45"><circle cx="160" cy="120" r="2"/><circle cx="360" cy="70" r="1.5"/><circle cx="560" cy="140" r="2"/><circle cx="1080" cy="100" r="1.5"/><circle cx="1120" cy="250" r="2"/></g>
""",
    "tower": """
<rect width="1200" height="700" fill="var(--bg)"/>
<path d="M0 700V480c240-120 480-120 720 0s300 90 480 40v180z" fill="var(--surface2)" opacity=".8"/>
<path d="M0 700V560c240-100 500-100 760 0s290 70 440 30v110z" fill="var(--surface)" opacity=".9"/>
<path d="M520 610V230h160v380M490 230h220l-35-68h-150zM520 230l45-100h70l45 100M600 130V50M520 320h160M520 400h160M520 480h160M520 560h160" fill="var(--surface2)" stroke="var(--accent)" stroke-width="5" opacity=".95"/>
<path d="M540 170l-40-46 44 22zM660 170l40-46-44 22zM600 50l-28-32M600 50l28-32" fill="none" stroke="var(--accent)" stroke-width="5" opacity=".7"/>
<ellipse cx="600" cy="620" rx="340" ry="58" fill="none" stroke="var(--accent)" stroke-width="7" opacity=".55"/>
<ellipse cx="600" cy="620" rx="250" ry="36" fill="none" stroke="var(--accent)" stroke-width="5" opacity=".35"/>
<g fill="var(--accent)" opacity=".55"><circle cx="270" cy="470" r="6"/><circle cx="330" cy="420" r="4"/><circle cx="900" cy="450" r="5"/><circle cx="960" cy="380" r="4"/><circle cx="840" cy="330" r="3"/></g>
<rect x="568" y="300" width="64" height="90" rx="4" fill="var(--accent)" opacity=".35"/>
""",
    "haven": """
<rect width="1200" height="700" fill="var(--bg)"/>
<circle cx="960" cy="150" r="110" fill="var(--accent)" opacity=".12"/>
<path d="M0 460c180 40 330 40 510 0s330-40 520 0 160 30 170 30v210H0z" fill="var(--surface)" opacity=".85"/>
<path d="M0 520c160-40 320-40 480 0s350 40 720 0M0 580c180-40 340-40 520 0s340 40 680 0M0 640c180-40 360-40 540 0s340 40 660 0" fill="none" stroke="var(--secondary)" stroke-width="7" opacity=".28"/>
<path d="M560 450V210M560 230l190 180H560zM560 240l110 50-110 60-110-60z" fill="var(--surface2)" stroke="var(--accent)" stroke-width="5" opacity=".9"/>
<path d="M420 450h280l-40 55H460z" fill="var(--surface2)" stroke="var(--accent)" stroke-width="5" opacity=".9"/>
<path d="M240 460h110v90H240zM270 420h50v40h-50zM820 430h130v120H820z" fill="var(--surface2)" stroke="var(--muted)" stroke-width="4" opacity=".65"/>
<path d="M120 300c90-70 190-90 290-90M820 240c70-30 140-30 210 0" fill="none" stroke="var(--secondary)" stroke-width="5" opacity=".35"/>
<g fill="var(--ink)" opacity=".45"><circle cx="190" cy="120" r="2"/><circle cx="360" cy="80" r="1.5"/><circle cx="680" cy="110" r="2"/><circle cx="1080" cy="240" r="1.5"/></g>
""",
    "grove": """
<rect width="1200" height="700" fill="var(--bg)"/>
<path d="M0 700V260c140-130 300-130 440 0 140-160 330-160 470 0 110-90 220-90 290 20v420z" fill="var(--surface)" opacity=".72"/>
<path d="M120 700V260M420 700V180M780 700V220M1090 700V290" stroke="var(--surface2)" stroke-width="70" opacity=".9"/>
<path d="M120 260c-100 0-170 70-170 160 0 90 80 160 170 160s170-70 170-160c0-90-70-160-170-160zM420 180c-130 0-220 100-220 220 0 130 90 220 220 220s220-90 220-220c0-120-90-220-220-220zM780 220c-110 0-190 80-190 190 0 110 80 190 190 190s190-80 190-190c0-110-80-190-190-190zM1090 290c-80 0-140 60-140 140 0 80 60 140 140 140s140-60 140-140c0-80-60-140-140-140z" fill="var(--surface2)" opacity=".82"/>
<path d="M600 0 280 700h100L630 0zM850 0 590 700h70L890 0z" fill="var(--accent)" opacity=".14"/>
<ellipse cx="600" cy="590" rx="190" ry="42" fill="none" stroke="var(--accent)" stroke-width="6" opacity=".55"/>
<path d="M480 600h240M520 640h160" stroke="var(--muted)" stroke-width="4" opacity=".5"/>
<g fill="var(--accent)" opacity=".6"><circle cx="520" cy="470" r="6"/><circle cx="610" cy="440" r="5"/><circle cx="690" cy="480" r="6"/></g>
""",
    "darkhill": """
<rect width="1200" height="700" fill="var(--bg)"/>
<circle cx="980" cy="130" r="90" fill="var(--accent)" opacity=".10"/>
<path d="M0 700V420c160-20 280-60 400-140 140 100 280 150 480 160 120 6 230 20 320 60v200z" fill="var(--surface2)" opacity=".8"/>
<path d="M0 700V520c230-30 400-90 540-190 140 110 330 170 660 180v190z" fill="var(--surface)" opacity=".95"/>
<path d="M450 520 520 330l20 80 35-130 30 110 25-70 30 120 30-85 22 75 40-45 36 135z" fill="var(--surface2)" stroke="var(--accent)" stroke-width="5" opacity=".92"/>
<path d="M520 330V250M540 410V300M575 280V180M605 390V260M630 320V230M660 345V270M700 365V300" stroke="var(--accent)" stroke-width="5" opacity=".58"/>
<path d="M430 520h320M480 570h220" stroke="var(--muted)" stroke-width="4" opacity=".55"/>
<path d="M0 650c250-30 450-30 650 0s320 25 550 0v50H0z" fill="var(--bg)" opacity=".7"/>
<g fill="var(--secondary)" opacity=".4"><circle cx="250" cy="240" r="5"/><circle cx="330" cy="300" r="4"/><circle cx="880" cy="260" r="4"/><circle cx="980" cy="330" r="5"/></g>
""",
    "generic": """
<rect width="1200" height="700" fill="var(--bg)"/>
<path d="M0 700V460l240-180 180 140 180-220 220 240 190-150 190 190v220z" fill="var(--surface2)" opacity=".75"/>
<path d="M0 700V560l300-160 240 140 260-190 200 160 200-110v300z" fill="var(--surface)" opacity=".9"/>
<path d="M600 120l240 240-240 240-240-240z" fill="none" stroke="var(--accent)" stroke-width="7" opacity=".35"/>
<path d="M0 650c240-40 420-40 600 0s360 40 600 0v50H0z" fill="var(--bg)" opacity=".7"/>
""",
}
