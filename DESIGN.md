---
name: voicebox
description: "Anodized dark-graphite pro-audio console for zero-login gaming voice squads"
colors:
  chassis-bg: "#0c0d10"
  recessed-well: "#111317"
  module-surface: "#171a20"
  raised-key: "#20242c"
  overlay-surface: "#272b35"
  chalk-accent: "#f0f2f6"
  chalk-ink: "#0c0d10"
  primary-ink: "#edf0f5"
  secondary-ink: "#9ca3b0"
  muted-ink: "#6c7382"
  signal-speak: "#28d170"
  signal-speak-bright: "#45e688"
  signal-warn: "#efb034"
  signal-danger: "#ef535b"
typography:
  sans:
    fontFamily: "-apple-system, BlinkMacSystemFont, PingFang SC, HarmonyOS Sans SC, MiSans, Microsoft YaHei UI, Microsoft YaHei, Noto Sans SC, sans-serif"
    fontSize: "14px"
    fontWeight: 500
    lineHeight: 1.5
  mono:
    fontFamily: "ui-monospace, SF Mono, JetBrains Mono, Menlo, Consolas, monospace"
    fontSize: "12px"
    fontWeight: 600
    lineHeight: 1.4
rounded:
  xs: "4px"
  sm: "6px"
  md: "8px"
  lg: "10px"
  panel: "11px"
spacing:
  tight: "8px"
  base: "14px"
  module: "16px"
components:
  button-primary:
    backgroundColor: "{colors.chalk-accent}"
    textColor: "{colors.chalk-ink}"
    rounded: "{rounded.md}"
    padding: "0 18px"
    height: "42px"
  button-secondary:
    backgroundColor: "{colors.raised-key}"
    textColor: "{colors.primary-ink}"
    rounded: "{rounded.sm}"
    padding: "0 13px"
    height: "36px"
  channel-card:
    backgroundColor: "{colors.module-surface}"
    textColor: "{colors.primary-ink}"
    rounded: "{rounded.lg}"
    padding: "14px"
---

# Design System: voicebox

## Overview

**Creative North Star: "Pro-Audio Hardware Console"**

voicebox looks and behaves like dedicated dark-anodized desktop audio gear rather than a generic SaaS dashboard or AI chat template. Every surface has a mechanical job: the matte chassis drops behind recessed acoustic wells, hardware modules sit cleanly framed with crisp single-pixel top bevels, and color carries strictly functional meaning instead of atmospheric decoration.

The interface explicitly rejects generic AI dark-mode conventions: zero blurple/indigo buttons or gradients, zero glowing neon borders, zero pill-badge soup in toolbars, zero horizontal divider hairlines between every form row, and zero chatbot-style prompt boxes.

**Key Characteristics:**
- Dark graphite layering (`#0c0d10` chassis -> `#111317` recessed wells -> `#171a20` modules -> `#20242c` raised controls).
- Monochrome chalk-white primary controls paired with strict signal semantics.
- Voice-first room topology: 2–8 teammate audio channels take center stage with live per-channel PPM metering, while ephemeral text chat sits in a compact right-hand column.

## Colors

Restrained neutral graphite surfaces paired with crisp monochrome interactive keys and strict audio signal colors.

### Neutral Surfaces & Inks
- **Chassis Ground** (`#0c0d10`): Root viewport floor behind lobby and room stage.
- **Recessed Well** (`#111317`): Form inputs, meter housings, pre-flight mic bay, inline volume fader drawer, and right-hand chat column.
- **Module Surface** (`#171a20`): Launcher chassis, teammate channel cards, top status bar, and bottom audio control deck.
- **Raised Key** (`#20242c`) / **Overlay Surface** (`#272b35`): Secondary buttons, active segmented rocker tabs, transport keys, and toast notifications.
- **Inks**: Primary `#edf0f5`, secondary `#9ca3b0`, muted `#6c7382`, inactive `#4a505c`.

### Primary & Signal Roles
- **Chalk Key** (`#f0f2f6` bg / `#0c0d10` ink): Reserved exclusively for the primary launch CTA (`加入房间`), active message send state, and recording keybind button.
- **Phosphor Speak** (`#28d170` / `#45e688`): Exclusively live voice transmission, speaking perimeter frame, active mic LED pips, and low-latency (<80 ms) telemetry.
- **Calibrated Amber** (`#efb034`): Exclusively VAD threshold needle, hot meter zone (`>72%`), host crown, deafened lock, and reconnecting state.
- **Signal Crimson** (`#ef535b`): Exclusively muted mic deck key, clipping meter zone (`>90%`), room-full / disconnected errors, and kick/mute actions.

## Typography

**Body / UI Sans & Tabular Mono:** Native system CJK sans stack for fast zero-download rendering, paired with monospace tabular figures for room codes (`[A-HJ-KM-NP-Z2-7]{10}`), timestamps, RTT, packet loss, bitrate, and percentages.

### Hierarchy
- **Brand / Modal Title** (`14px`, weight `600`, tight tracking): Launcher header, settings dialog title.
- **Channel Nickname** (`14px`, weight `600`): Participant module header.
- **Body / Chat Copy** (`13px`, line-height `1.45`–`1.5`): Chat messages, settings descriptions, compact form controls (`36px`–`38px` height).
- **Mono Telemetry & Readouts** (`11px`–`12px`, `tabular-nums`): Room occupancy, latency, timestamps, threshold numbers, and gain percentages.

## Layout

- **Join Lobby (`JoinPage.vue`)**: Centered compact desktop launcher (`max-w-[468px]`) containing top bezel bar, room code & live 8-pip occupancy preview, nickname field, embedded acoustic pre-flight well (mode rocker + 38-LED meter + loopback/mic check), dual toggle strip, and full-width chalk CTA.
- **Voice Room (`RoomPage.vue`)**:
  - Top bar (`48px`): Room status dot, room code, single copy-invite action, inline pipe-delimited telemetry readout (`1/8 人 | 39 ms | 丢包 0% | ↓34 ↑24 kbps`), and leave action.
  - Desktop (`>= 1024px`): Left column pairs the Voice Squad Stage (`grid-cols-1 sm:grid-cols-2` for `<=4` members inside `max-w-[920px]`, expanding to `xl:grid-cols-3` inside `max-w-[1160px]` for `5–8` members, `items-start` so expanding one peer fader never stretches sibling cards) above a single-row bottom hardware audio deck (`Avatar` + status, mode segmented rocker + 26-LED mic meter, `开麦中`/`已静音` + `拒听` + `设置` switches); right column is the fixed-width (`340px` / `364px`) ephemeral `ChatPanel`.
  - Mobile (`< 1024px`): Top segmented switcher (`成员 N` | `聊天`) with RTT readout, single-column scrollable list/chat, and bottom compact dock.

## Elevation & Depth

Surface contrast comes from recessed wells (`inset 0 1px 2px rgb(0 0 0 / 32%)`) versus framed hardware modules (`1px solid rgb(255 255 255 / 13%)` + subtle `inset 0 1px 0 rgb(255 255 255 / 4.5%)`), rather than blurry drop shadows or colored neon halos. Only modal overlays and toasts carry deep structural drop shadows (`0 24px 64px rgb(0 0 0 / 70%)`).

## Shapes

- **Channel & Control Geometry**: Hardware squircle avatars (`9px` radius), channel cards (`10px`), launcher bezel (`11px`), standard controls & wells (`7px`–`8px`), compact chips & keycaps (`5px`–`6px`), and precision meter ticks (`1px` inside `4px` housing).

## Components

- **ParticipantCard**: Displays squircle `Avatar`, nickname, host crown (`warn`), inline bordered `我` micro-tag, quick host/volume controls, live status dot, compact 24-LED `LevelMeter` wired to real local/remote audio RMS, and expandable inline gain fader drawer (`0%–200%`). Speaking state switches border to `border-speak/70` and surface tint to `bg-speak-soft/65`.
- **LevelMeter**: Calibrated segmented LED bar (`24–40` ticks) transitioning from idle steel (`#9ba5b8`) / phosphor speak (`#45e688`) to hot amber (`>72%`) and clip crimson (`>90%`), with a vertical `2px` amber needle for VAD threshold.
- **Segmented**: Recessed rocker group (`bg-well`) with lifted keycap active option (`bg-raised` + subtle top highlight).
- **ChatPanel**: Compact flush header (`40px`), single-line terminal system logs (`HH:MM + message`), tight message rows (`28px` squircle avatars + copy button on hover), and a flush bottom input strip (`textarea` + crisp `发送` button).

## Do's and Don'ts

### Do:
- **Do** preserve `1px` crisp surface borders and `tabular-nums` alignment on all numeric readouts.
- **Do** keep peer moderation buttons (`本地音量`, `静音`, `移出`) mounted and accessible without hover-only hiding.
- **Do** keep `placeholder:font-sans placeholder:tracking-normal` whenever styling monospaced inputs that carry Chinese placeholder copy.

### Don't:
- **Don't** introduce indigo, purple, gradient text, blurred neon rings, or ChatGPT-style floating prompt boxes.
- **Don't** wrap status metrics in `rounded-full` pill capsules or place `border-t` hairlines between every consecutive control row.
- **Don't** remove required E2E anchors (`昵称`, `加入房间`, `移出`, `当前在线 1 / 8 人`, `你已被移出房间`, `room`, `card`, `chat-input`, `chat-list`, `left-message`, `data-state`, `data-self`, `data-host`).
