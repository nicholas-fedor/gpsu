---
title: Themes
description: The bundled themes, your own themes, and imports from other apps
weight: 4
---

Each user picks a mode on My account. The mode is System, Light, or Dark. Each user also picks a light theme and a dark theme. System follows the device's setting. Until a user picks, the site's defaults apply. Admins set those on the Themes tab of Settings.

gpsu ships its own two themes and 25 popular ones. Among them are GitHub, Dracula, Catppuccin, Solarized, Nord, Gruvbox, Tokyo Night, and VS Code's Dark Modern and Light Modern. Each bundled theme's info tip names its author and license. [THIRD_PARTY_NOTICES.md](https://github.com/nicholas-fedor/gpsu/blob/main/THIRD_PARTY_NOTICES.md) holds each license in full.

A theme is a palette of 15 colors. gpsu derives every other color from it. It then raises any color that falls short of WCAG 2.2 contrast. Text needs 4.5:1. Borders and chart lines need 3:1. Admins duplicate a theme to change it. The editor sets the palette and can set any of the 38 tokens by hand. gpsu checks a token set by hand but never changes it. Export writes a theme as a gpsu theme file. Import reads gpsu themes and VS Code color themes. It also reads color schemes from Windows Terminal, iTerm2, and Ghostty. gpsu shows what it read and what it raised before it keeps an import. Added themes go into backups with the settings.
