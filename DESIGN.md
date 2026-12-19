---
name: voicebox
description: "Warm charcoal & vinyl-lounge dark UI for zero-login gaming voice parties"
colors:
  chassis-bg: "#151412"
  recessed-well: "#1b1916"
  module-surface: "#201e1b"
  raised-key: "#2a2622"
  overlay-surface: "#35302b"
  coral-accent: "#eb6e4b"
  coral-ink: "#fffaf5"
  warm-lamp: "#e6ac3f"
  primary-ink: "#f4efe6"
  secondary-ink: "#b5aca0"
  muted-ink: "#837a6f"
  signal-speak: "#4ed48a"
  signal-danger: "#de5454"
typography:
  sans:
    fontFamily: "-apple-system, BlinkMacSystemFont, PingFang SC, HarmonyOS Sans SC, MiSans, Microsoft YaHei UI, Microsoft YaHei, Noto Sans SC, sans-serif"
    fontSize: "14px"
    fontWeight: 500
    lineHeight: 1.5
  mono:
    fontFamily: "ui-monospace, SF Mono, JetBrains Mono, Menlo, Consolas, monospace"
    fontSize: "14px"
    fontWeight: 600
    lineHeight: 1.4
rounded:
  sm: "9px"
  md: "11px"
  lg: "16px"
  full: "999px"
spacing:
  tight: "10px"
  base: "14px"
  module: "20px"
components:
  button-primary:
    backgroundColor: "{colors.coral-accent}"
    textColor: "{colors.coral-ink}"
    rounded: "{rounded.md}"
    padding: "0 22px"
    height: "46px"
  button-secondary:
    backgroundColor: "{colors.raised-key}"
    textColor: "{colors.primary-ink}"
    rounded: "{rounded.sm}"
    padding: "0 15px"
    height: "38px"
  lounge-card:
    backgroundColor: "{colors.module-surface}"
    textColor: "{colors.primary-ink}"
    rounded: "{rounded.lg}"
    padding: "16px"
---

# Design System: voicebox

## Overview

**Creative North Star: "深夜聚会黑胶台 (Warm Charcoal Vinyl Lounge)"**

voicebox trades cold developer-console monochrome and AI-template boxiness for a warm, personal gaming living room (`#151412` warm charcoal, `#201e1b` matte walnut modules, `#eb6e4b` terracotta coral primary accent, `#e6ac3f` warm lamp amber). Surfaces separate by warm tonal steps and soft shadows rather than `1px` white wireframes.

**Key Characteristics:**
- Warm charcoal hierarchy (`#151412` ground -> `#1b1916` wells & lounge chat -> `#201e1b` cards & floating control dock -> `#2a2622` raised controls).
- Human-centered typography: native sans-serif carries UI copy, chat, timestamps, and percentages (`tabular-nums`); monospace stays scoped to spoken 10-char room codes.
- Cohesive, generous geometry (`16px` cards/docks, `10px–12px` buttons/inputs, circular `999px` avatars & smooth fluid capsule sound bars).

## Colors

- **Ground & Surfaces**: `#151412` chassis, `#1b1916` recessed wells and right-hand chat bay, `#201e1b` seat cards / floating control island / join form, `#2a2622` secondary keys and active segmented options, `#35302b` overlay hover/toast.
- **Inks**: Warm ivory `#f4efe6`, sandstone secondary `#b5aca0`, muted `#837a6f`, dim `#595249`.
- **Accents & Signals**:
  - **Terracotta Coral** (`#eb6e4b` / hover `#f27e5d` / ink `#fffaf5`): Primary CTA (`加入房间`), chat send, switches, sliders.
  - **Warm Amber** (`#e6ac3f`): Host crown, VAD threshold marker needle, deafened lock, reconnecting state.
  - **Sage Speak Green** (`#4ed48a` / bright `#6de2a1`): Active voice rings, live level bar, connected latency.
  - **Brick Red** (`#de5454`): Muted mic key, kick action, overload signal, room-full/error alerts.

## Typography

Clean CJK sans-serif hierarchy (`26px–30px` lobby headline, `18px` room stage title, `15px` teammate names, `13px–14px` body & chat). Monospace (`JetBrains Mono / SF Mono`) is strictly reserved for the 10-character spoken room code and keycap/latency details.

## Layout

- **Lobby (`JoinPage.vue`)**: Asymmetric living-room split (`max-w-[840px]`): left greeting & live room ticket (with paste-any-URL code extraction and 8-dot occupancy preview); right fast-path join form (`昵称` + `房间码或邀请链接` + primary `加入房间` CTA above the recessed audio pre-flight well).
- **Room (`RoomPage.vue`)**:
  - Compact top bar (`56px`) with live status dot, grouped room code + `邀请队友`, collapsible network telemetry pill (`data-testid="net-stats"`), and `离开`.
  - Centered lounge seat grid (`my-auto`, `1–4` members 2-col inside `max-w-[780px]`, `5–8` members up to 3-col inside `max-w-[1060px]`, `items-start`). Host moderation (`静音` / `移出`) stays isolated top-right while personal volume control sits beside each teammate's live sound bar at bottom.
  - **Floating Party Control Island** at bottom without duplicating self-card avatar/name; includes full mode switcher, inline VAD threshold calibration popover (`门限`), real-time mic bar, and transport keys across both desktop and mobile (`<1024px`).
  - **Right-hand Companion Chat (`ChatPanel.vue`)**: Recessed `#1b1916` rounded lounge column with click-to-copy messages (`已复制` feedback).

## Components & Elevation

- Tonal layering + soft shadows (`0 10px 28px rgb(0 0 0 / 26%)` on cards, `0 14px 36px rgb(0 0 0 / 45%)` on floating dock) + `inset 0 1px 0 rgb(255 247 235 / 5%)` top warm edge instead of harsh border wireframes.
- Fluid capsule `LevelMeter` replaces blocky square oscilloscope grids.

## Do's and Don'ts

- **Do** keep `normalizeRoom` extracting 10-char codes from pasted invite URLs/spaces and preserve every E2E test anchor (`昵称`, `加入房间`, `移出`, `当前在线 1 / 8 人`, `你已被移出房间`, `room`, `card`, `chat-input`, `chat-list`, `left-message`, `data-state`, `data-self`, `data-host`).
- **Don't** duplicate self avatar/meter in the bottom dock, hide mobile mic controls, or reintroduce cold `#0c0d10` / blurple / 1px wireframe boxes.
