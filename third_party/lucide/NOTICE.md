# Lucide icons

This directory contains only the SVG files used by Nada. The SVGs are original
upstream bytes, obtained from the official repository at
https://github.com/lucide-icons/lucide/tree/d12716834ef2abe45c351e72f023ab69b6738fe2/icons.

Commit: d12716834ef2abe45c351e72f023ab69b6738fe2

Lucide is under the ISC License (Copyright © 2026 Lucide Icons and
Contributors), with the MIT License applying to Feather-derived icons
(Copyright © 2013–present Cole Bemis). The exact upstream license and
attribution list is retained in `licenses/lucide.txt` in the repository
and embedded by `lucide_icons.go` in the executable. The package distributes
that license along with its other notices. The original outlined heart icon
is also used to derive a filled state by changing its root fill from
`none` to `currentColor` at application initialization.
No network or Lucide runtime library is required.

Names in older Lucide releases such as `history` and `align-left` are
not present as SVG files in this pinned tree. Nada uses the actual
`clock-arrow-left` and `text-align-start` icons, respectively.
