---
version: 3
slug: "web-src-app-vue"
primary_target: "web/src/App.vue"
related_targets: ["web/src/components/JoinPage.vue","web/src/components/RoomPage.vue","web/src/components/ChatPanel.vue","web/src/components/ParticipantCard.vue","web/src/components/SettingsModal.vue","web/src/style.css","web/src/ui/Avatar.vue","web/src/ui/LevelMeter.vue","web/src/ui/Segmented.vue","web/src/room.ts"]
---

# voicebox 前端界面

## Scope

`web/src` 全部界面与交互辅助：`App.vue`、`JoinPage.vue`、`RoomPage.vue`、`ChatPanel.vue`、`ParticipantCard.vue`、`SettingsModal.vue`、`style.css`、`room.ts` 及 `ui/` 原语。

## Mode

Operate（私人聚会黑胶台 / 游戏开黑向）。

## Direction contract

THESIS: 私人聚会黑胶台（暖炭客厅包厢）：非对称邀约大厅（支持粘贴完整链接直提房号 + 秒进路径优先）+ 垂直居中语音席位舞台 + 无重复自显的浮动控麦控制岛（含原地 VAD 门限弹层与全功能移动端底栏）+ 可点击复制消息的圆角伴随聊天区。拒绝冷灰白线 SaaS 仪表盘、蓝紫渐变、重复自我卡片与悬浮 `↑` 对话框。

OWN-WORLD: 暖炭棕黑四级表面（#151412 / #1b1916 / #201e1b / #2a2622），陶土珊瑚橘（#eb6e4b）做主键与交互焦点，暖灯琥珀（#e6ac3f）做房主与门限刻度，鼠尾草绿（#4ed48a）做说话与正常网络，砖红（#de5454）做静音与踢出；圆形头像配声波环，连续胶囊声浪条，靠暖色调明暗和轻投影区分层阶。
