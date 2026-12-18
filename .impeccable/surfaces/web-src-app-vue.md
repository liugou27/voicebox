---
version: 2
slug: "web-src-app-vue"
primary_target: "web/src/App.vue"
related_targets: ["web/src/components/JoinPage.vue","web/src/components/RoomPage.vue","web/src/components/ChatPanel.vue","web/src/components/ParticipantCard.vue","web/src/components/SettingsModal.vue","web/src/style.css","web/src/ui/Avatar.vue","web/src/ui/LevelMeter.vue","web/src/ui/Segmented.vue"]
---

# voicebox 前端界面

## Scope

`web/src` 全部界面：`App.vue`、`JoinPage.vue`、`RoomPage.vue`、`ChatPanel.vue`、`ParticipantCard.vue`、`SettingsModal.vue`、`style.css` 及 `ui/` 原语。会话逻辑、音频引擎、E2E 锚点保持稳定。

## Mode

Operate。

## Audience and job

夜里戴着耳机的队友：点开链接，几秒内进房开口；之后余光扫一眼就知道谁在说、自己的麦是开是关。

## Constraints

- 保留标签「昵称」、按钮「加入房间」「移出」、文案「当前在线 N / M 人」「你已被移出房间」，以及 data-testid `room`、`card`、`chat-input`、`chat-list`、`left-message` 和 `data-state`、`data-self`、`data-host`。
- 页面保持轻量：不引入字体文件和图片。
- 退出、移出、静音的红色只出现在这些动作和状态上。

## Direction contract

THESIS: 专业音频硬件台风的语音优先开黑房：紧凑桌面启动器大厅 + 语音席位主舞台（实时队员声浪条 + 底部调音台）+ 右侧紧凑伴随聊天栏。它拒绝的是 AI 暗黑蓝紫模板、居中的双栏 SaaS 表单卡片、80% 空洞文字聊天区与 ChatGPT 式输入框。

OWN-WORLD: 深石墨碳灰四级机箱层阶（#0c0d10 / #111317 / #171a20 / #20242c），高对比单色白灰主按钮，磷光绿仅用于说话与低延迟信号，琥珀仅用于门限刻度/房主/拒听/重连，信号红仅用于静音/过载/移出/断线；方圆角通道徽标，精密分段电平刻度条。

STORY: 点开链接，在紧凑启动器完成昵称与试音，一键加入；主舞台立刻看到所有队友席位和实时说话电平，右侧发房号密码，底栏一瞥控麦。

FIRST VIEWPORT: 顶部 48px 单行控制台（房间码、单次复制按钮、管道分隔延迟与丢包）；主舞台 `grid` 展示 2–8 个通道卡（带实时音浪条与单人音量抽屉），底部单行硬件控制台；右侧 340px–364px 紧凑聊天列与贴底发送栏。
