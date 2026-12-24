# Brand assets

| File | Used for |
|---|---|
| `logo.svg` | App icon / favicon: a flame sliced by a diagonal firebreak, embers drifting across the gap |
| `banner.svg` | README hero (1280×440) |
| `banner.png` | 2× raster of the banner for social cards (`og:image`, 2560×880) |
| `demo.svg` | Terminal illustration for `firebreak verify` + `firebreak twin` (1040×620) |

## Typography

All text in the SVG assets is **converted to vector outlines**, so the files render
identically everywhere — GitHub, npm, a browser without webfonts, or an image
proxy — and contain no `<text>` elements or font files.

The typefaces used are:

- **[Instrument Serif](https://fonts.google.com/specimen/Instrument+Serif)** (regular and italic) — wordmark, stat numerals, the *telemetry* accent.
- **[Geist](https://fonts.google.com/specimen/Geist)** — tagline and stat labels.
- **[Geist Mono](https://fonts.google.com/specimen/Geist+Mono)** — terminal output, labels and metadata.

All three are licensed under the [SIL Open Font License 1.1](https://openfontlicense.org).
The outlines were produced with HarfBuzz shaping + fontTools.

## Palette

| Token | Value |
|---|---|
| Canvas | `#0b0b0e` → `#0e0b0b` |
| Ember gradient | `#ffe08a` → `#ff9a3d` → `#ef471a` |
| Wordmark light | `#fff7ea` → `#ffe2b3` → `#ffb661` → `#ff8e38` |
| Ink | `#e9edf5` |
| Muted | `#98918a` |
| Success (terminal) | `#4ade80` |
| Placeholder IP note | `192.168.1.50` / `192.168.1.51` are examples only |

`site/` loads Instrument Serif, Geist and Geist Mono from Google Fonts; the SVG
assets and README do not make any network requests.
