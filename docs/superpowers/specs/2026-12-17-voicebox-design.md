# voicebox 设计文档

开黑语音房：前后端分离架构——独立 Web 前端（Vue 3 + Tailwind CSS） + 纯 Go 后端服务（REST API + WSS 信令 + SFU 媒体转发）。本文描述 v2（前后端分离与电竞界面重构版）。

## 1. 目标与验收

**产品**：朋友点开邀请链接进入同一房间即可语音，免登录。

**规模假设**：每房 2–6 人（硬上限 8），长期并发低于 200 人。

**验收标准**

1. 两个处于不同网络（家庭宽带、手机热点）的浏览器进入同一房间后 3 s 内互相可听。
2. 一方短暂断网后自动重连，另一方在 15 s 内恢复收听。
3. 房主踢人后，被踢者 3 s 内离房且不再收到媒体。
4. 单元测试、集成测试、浏览器 E2E 全部通过。
5. 前端（静态 SPA，可独立托管于 Nginx / CDN）与 Go 后端（`/api/*`、`/ws`、`/healthz` + `UDP` 媒体）独立构建与部署。

**核心功能**：邀请链接进房、进房前房间人数预览与麦克风试音、昵称、自由麦、语音激活（实时声浪条 + 灵敏度门限）、自定义按键按住说话、静音、拒听（联动闭麦且服务端停发）、输入/输出设备选择、单人音量记忆、说话光环指示、实时延迟与丢包监控、房间内文字聊天、进退房提示音、房主踢人与静音他人、断线重连、仅收听模式（支持中途开麦）。

## 2. 架构

```
   静态页面（Nginx / CDN / Vite）          HTTPS REST + WSS 信令           UDP · SRTP 音频
浏览器 ──────────────────────────▶ 前端静态资源       Go voicebox ◀───────── 浏览器 A/B/C/D
                                 (或反代 /api /ws)   REST·信令·SFU
```

1. **前后端彻底分离**：Go 二进制 `voicebox`（模块名 `voicebox`）不再嵌入静态资源，只提供 `/healthz`、`/api/*` 与 `/ws` 信令以及 SFU 媒体转发；前端 `web/` 独立构建部署（生产由 Nginx 托管静态资源并反代 `/api` 与 `/ws`，或通过 `VOICEBOX_CORS_ORIGINS` 跨站直连）。
2. 媒体拓扑为 SFU：每个浏览器与服务器建立 1 条 PeerConnection，上行自己的麦克风音轨，下行其他成员的音轨。服务器不解码，原样转发 RTP。
3. 端口：后端 HTTP/WSS 监听 `VOICEBOX_LISTEN`（独立部署时常用 `:8080` 或 `:443`）、媒体 `VOICEBOX_UDP_PORT`/udp（全部媒体经 UDPMux 共用一个端口）。
4. 状态全部在内存（含每房最近 50 条文字聊天记录）：房间为空即删除，无数据库。

**技术栈**：Go 1.27、pion/webrtc v4、gorilla/websocket、`golang.org/x/crypto/acme/autocert`、`log/slog`；前端 Vue 3 + TypeScript + Vite + Tailwind CSS + Lucide Icons；E2E 用 Playwright。

## 3. 服务端

### 3.1 目录

```
cmd/voicebox/main.go   配置、日志、API/WS/TLS 服务启动
internal/config/       环境变量配置（含 CORS 与 TLS 模式）
internal/room/         房间、成员与房间内瞬时聊天记录纯逻辑
internal/sfu/          PeerConnection 生命周期、音轨转发、协商队列
internal/signal/       信令消息、Hub、WebSocket 会话、限流
internal/httpapi/      纯后端路由：/healthz、/api/rooms/{code}、/ws、CORS 中间件
web/                   独立前端源码（Vue 3 + Tailwind CSS + Vite + E2E）
deploy/                Dockerfile.backend、Dockerfile.frontend、nginx.conf、docker-compose.yml
```

### 3.2 room

纯逻辑，不依赖 WebRTC。

```go
type Participant struct {
    ID, Nickname    string
    Muted, Deafened bool
}

// Join：房间不存在则创建。同一 sessionID 的成员仍在房间内时以新成员替换旧成员；离开未满 60 s 时沿用原加入顺位。两种情况下原为房主即保留房主身份。
// 返回房间供广播使用；房间为空时从 Registry 删除。
func (r *Registry) Join(roomID, sessionID string, p Participant) (room *Room, replacedID string, err error)
func (r *Registry) Leave(roomID, id string) (room *Room, err error)
func (r *Registry) SetMuted(roomID, id string, muted bool) (*Room, error)
func (r *Registry) SetDeafened(roomID, id string, deafened bool) (*Room, error)
func (r *Registry) Summary(roomID string) (count int, exists bool)
func (r *Registry) AppendChat(roomID string, msg ChatEntry) error
func (r *Room) ChatHistory() []ChatEntry
func (r *Room) HostID() string
func (r *Room) Participants() []Participant
```

规则：

- 房主是房间内最早加入且仍在的成员；房主主动离开、超时或被踢时按加入顺序顺延。同一 `sessionID` 顶替重连，或在离开后 60 s 内重新加入时，沿用原加入顺位，原为房主即恢复房主身份。
- `SetDeafened(true)` 在房内锁下原子地同时将 `muted` 置为 `true`（拒听联动闭麦）；`SetDeafened(false)` 仅取消拒听，保持 `muted` 不变（需手动开麦）。
- 每房人数上限与房间总数上限在此强制执行，超出返回错误。

### 3.3 sfu

```go
type Engine interface {
    AddPeer(roomID, peerID string, sendOffer func(sdp string)) error
    RemovePeer(roomID, peerID string) error
    // HandleOffer 处理客户端发来的 offer；处于 glare（服务端已有在途 offer）时返回 ("", nil) 静默忽略。
    HandleOffer(roomID, peerID, sdp string) (answer string, err error)
    // MarkReadyAndSubscribe 在 Hub 发出首个 answer 之后调用，将 Peer 置为 ready 并订阅既有音轨，避免 offer 先于 answer 到达客户端。
    MarkReadyAndSubscribe(roomID, peerID string) error
    HandleAnswer(roomID, peerID, sdp string) error
    SetMuted(roomID, peerID string, muted bool) error
    SetDeafened(roomID, peerID string, deafened bool) error
}

// New 返回 Engine 的实现；ICE 进入 failed 时调用 onClosed。
func New(cfg Config, onClosed func(roomID, peerID string)) (Engine, error)
```

- 每个 Peer 持有 1 个 `webrtc.PeerConnection`。媒体引擎仅注册 `audio/opus`（防止多编解码协商不一致导致原样转发失效），拦截器使用 `RegisterDefaultInterceptors`（NACK 缓冲重传与 RTCP 接收报告）。
- **Peer 状态**：`joining`（已建 PeerConnection，等待客户端首个 offer）→ `ready`（`MarkReadyAndSubscribe` 后进入，只有 `ready` 的 Peer 会被订阅）。`ready` 阶段仍允许客户端发起 `offer` 重协商（例如从仅收听切换为开麦）。
- **发布与订阅隔离**：`OnTrack` 触发时（同一 SSRC 重复触发忽略）为该发布者向房间内每个 `ready` 订阅者维护独立的 `(publisher, subscriber)` 转发绑定与 `TrackLocalStaticRTP`（`ID` 与 `StreamID` 均为发布者成员 ID），使各订阅者有独立的 RTP 发送控制与序列号状态。
- **订阅既有音轨**：`MarkReadyAndSubscribe` 把房间内已发布的全部音轨 `AddTrack` 到该 PeerConnection 并触发协商。
- **移除**：`RemovePeer` 停止转发协程、关闭 PeerConnection，并在其他存在对应 `RTPSender` 的 Peer 上 `RemoveTrack` 后触发协商。
- **静音与拒听**：`SetMuted(true)` 停止向各订阅者转发该发布者的 RTP，`SetDeafened(true)` 跳过向该订阅者的所有下行 `WriteRTP`；两者都继续读取上游以维持流，拒听由此节省带宽并由服务端强制止听。某个 `(publisher, subscriber)` 绑定恢复转发时（发布者取消静音或订阅者取消拒听），该绑定的首个恢复包 `SequenceNumber` 接续上一个已发送包加 1，`Timestamp` 接续一个帧长（20 ms 的 Opus 包为 960），并置 `Marker = true`；之后的包保持上游的序号与时间戳增量，使接收端看到的流保持连续。
- **协商队列与防冲突（Perfect Negotiation）**：服务端作为 impolite peer、客户端作为 polite peer。每个 Peer 同一时刻只有 1 个服务器发起的 offer 在途；流程：置 pending → 取 pending → `CreateOffer` → `SetLocalDescription` → 等 ICE 收集完成 → `sendOffer(sdp)` → 等 answer（10 s 超时，超时调用 `onClosed`）。在途期间的新变更合并为下一轮；在途期间收到客户端 `offer` 时由 `HandleOffer` 静默忽略，由客户端回滚并在应答完服务端 `offer` 后自动重发。
- **连接配置**：ICE 经 UDPMux 监听 `VOICEBOX_UDP_PORT`；`SettingEngine` 过滤 loopback 与虚拟网桥（如 `docker0` / `veth*`）并按需限定 IPv4，防止 `SetNAT1To1IPs` 生成重复或不可达候选。ICE 进入 `failed` 时调用 `onClosed`；Hub 对 `onClosed` 幂等处理，成员已不在房间或会话已替换时忽略。

### 3.4 signal

```go
type Session interface {
    Send(msg OutMessage)
    Close(code int, reason string)
    RemoteIP() string
}

type Hub struct{ /* rooms, engine, sessions */ }

func NewHub(rooms *room.Registry, engine sfu.Engine, limits Limits) *Hub
func (h *Hub) HandleMessage(s Session, raw []byte)
func (h *Hub) HandleClosed(s Session)
```

Hub 按消息调用 `room` 与 `sfu.Engine`，把房间事件推给相关 Session。WebSocket 会话实现 `Session`，负责读写泵与心跳；`HandleClosed(s)` 须按 `Session` 实例指针比对，若该成员已被同 `session` 新连接顶替（`4009`）则忽略旧连接关闭回调，避免误删新会话。

### 3.5 httpapi

- `GET /healthz` 返回 `200`（`{"status":"ok"}`）。
- `GET /api/rooms/{code}` 校验房间码并返回房间预览（`room`、`exists`、`participantCount`、`maxRoomSize`、`full`）。
- `GET /ws` 升级为 WebSocket；按 `VOICEBOX_CORS_ORIGINS` 或 `VOICEBOX_DOMAIN` 校验 `Origin`。
- CORS 中间件为 `/api/*` 与 `/healthz` 响应 `Access-Control-Allow-Origin` 与 `OPTIONS` 预检，支持前端独立域名或 Vite 开发服务器直连。

## 4. 信令协议

WebSocket + JSON 扁平对象，`type` 字段区分。双方都在 ICE 收集完成后才发送 SDP（客户端在拿到首条候选后设置 800 ms 收集超时兜底，避免虚拟网卡拖慢连接），因此没有 candidate 消息。客户端加入时发送初始 `offer`，后续订阅协商由服务器发起；仅收听成员中途开麦时，客户端可再次发送 `offer` 重协商（客户端为 polite peer、服务器为 impolite peer）。

### 4.1 消息

客户端 → 服务端：

| type | 字段 | 说明 |
|---|---|---|
| `join` | `room`, `nick`, `session` | 必须是连接后的第一条消息 |
| `offer` | `sdp` | 初始发布 offer（含麦克风或 `recvonly`），或 `ready` 后开麦重协商 offer |
| `answer` | `sdp` | 回复服务器的订阅 offer |
| `mute` | `on`，可选 `id` | 省略 `id` 表示自己；带 `id` 为房主软静音他人（对方可再手动开麦） |
| `deafen` | `on` | 自己拒听；开启时服务端与前端联动将本人置为静音 |
| `kick` | `id` | 房主操作 |
| `chat` | `text` | 发送房间文字聊天（1–500 字符） |
| `ping` | 无 | 心跳 |

服务端 → 客户端：

| type | 字段 | 说明 |
|---|---|---|
| `joined` | `self`, `host`, `participants`, `iceServers`, `maxParticipants` | `self` 为自身 `participant` 对象，`host` 为房主 `id`，`participants` 为其他成员；`iceServers` 固定为 `[]` |
| `participant-joined` | `participant` | 发给房间内其他成员 |
| `participant-left` | `id` | |
| `participant-update` | `id`, `muted`, `deafened` | 发给全体 |
| `host-changed` | `host` | |
| `chat` | `id`, `senderId`, `senderNick`, `text`, `ts` | 广播房间文字消息 |
| `chat-history` | `messages` | 入房时若存在近期聊天则下发（最多 50 条） |
| `offer` | `sdp` | 服务器发起的订阅协商 |
| `answer` | `sdp` | 回复客户端的发布 offer |
| `kicked` | `reason` | 随后以 4003 关闭连接 |
| `error` | `code`, `message` | 见 4.2 |
| `pong` | 无 | |

`participant` 对象：`id`、`nick`、`muted`、`deafened`。

### 4.2 错误码

| `error.code` | 触发条件 |
|---|---|
| `invalid-message` | JSON 解析或字段校验失败 |
| `not-joined` | `join` 之前发送其他消息 |
| `already-joined` | 重复 `join` |
| `room-full` | 房间满员 |
| `rooms-full` | 房间数达到上限 |
| `not-host` | 非房主执行 `kick` 或静音他人 |
| `no-such-participant` | `id` 不在房间内 |
| `invalid-state` | `joining` 阶段收到 `answer`，或没有在途服务器 `offer` 时收到 `answer` |

### 4.3 字段规则

- `room`：`^[A-HJ-KM-NP-Z2-7]{10}$`（字母不含 I、L、O、U，数字 2–7），服务端转大写后匹配。
- `nick`：去除首尾空白与控制字符后为 1–24 个字符。
- `session`：UUID，由客户端生成并保存在 `sessionStorage`。
- 成员 `id`：服务端生成的 8 位 `[a-z0-9]` 串，房间内唯一。

### 4.4 加入流程

新成员 Q 加入已有成员 P 的房间：

1. Q 点击「加入」：先创建并 `resume()` AudioContext，非仅收听时完成 `getUserMedia` 麦克风采集，再连接 WebSocket 并发送 `join{room, nick, session}`。服务器执行 `room.Join`（若同 `session` 的旧成员仍在，返回 `oldID`），随后以 `4009` 关闭旧连接、执行 `engine.RemovePeer(oldID)`，再执行 `engine.AddPeer(Q)`。
2. Q ← 服务器：`joined{self, host, participants: [P]}`；P ← 服务器：若发生同 `session` 顶替先收 `participant-left{id: oldID}`，再收 `participant-joined{Q}`（若顶替的是房主且成员 `id` 变更，另收 `host-changed`）。
3. Q：`addTrack(麦克风)` 后 `createOffer`；仅收听时 `addTransceiver('audio', {direction: 'recvonly'})` 后 `createOffer`。等待 ICE 收集完成或 800 ms 超时兜底后发出。
4. Q → 服务器：`offer{sdp}`。服务器执行 `engine.HandleOffer(Q)` 获取 `answer` 并立即发送给 Q，随后调用 `engine.MarkReadyAndSubscribe(Q)` 订阅 P 的音轨并触发服务端协商。
5. Q ← 服务器：`answer{sdp}`，随后 `offer{sdp}`（P 的音轨）。Q → 服务器：`answer{sdp}`。Q 的 `ontrack` 触发后播放 P。
6. 服务器：Q 的 ICE 连通后 `OnTrack` 触发，P 的 Peer `AddTrack`（Q 的音轨）并触发协商。
7. P ← 服务器：`offer{sdp}`（Q 的音轨）。P → 服务器：`answer{sdp}`。P 的 `ontrack` 触发后播放 Q。
8. 若 Q 初始为仅收听，后续开麦时将本地 transceiver `direction` 改为 `sendrecv`（或 `sendonly`）并调用 `replaceTrack(micTrack)` 后发送新 `offer`；若遇协商碰撞（glare），客户端回滚本地 offer、优先处理服务端 `offer` 并回复 `answer`，随后自动重发自己的 `offer`。

### 4.5 离开流程

成员 P 离开（WebSocket 关闭、ICE 失败、被踢、加入超时）：

1. Hub 执行 `room.Leave(P)` 与 `engine.RemovePeer(P)`，关闭 P 的 WebSocket。
2. Engine 停止 P 的转发；其他 Peer `RemoveTrack` 并触发协商。
3. 其他成员收到 `participant-left{id: P}`；房主变化时另发 `host-changed`。

（被同 `session` 的新连接顶替时走 4.4 加入流程的原位替换，保留原顺位与房主身份，并对旧连接发送关闭码 `4009`。成员离开后 60 s 内以同一 `session` 重新加入时，同样沿用原顺位与房主身份。）

### 4.6 WebSocket 关闭码

| code | 含义 | 客户端行为 |
|---|---|---|
| 1001 | 服务器关闭或心跳超时 | 自动重连 |
| 1008 | 入房频率超过单 IP 限流 | 显示连接已断开，不自动重连 |
| 4000 | 媒体连接失败或协商等待 answer 超时 | 自动重连 |
| 4008 | 加入后 30 s 内未完成发布协商 | 自动重连 |
| 4003 | 被房主移出（先收到 `kicked`） | 停留在已移出页面 |
| 4009 | 被同一 `session` 的新连接顶替 | 该连接静默结束 |

## 5. 前端

Vue 3 + TypeScript + Vite + Tailwind CSS + Lucide Icons，独立构建产物输出到 `web/dist/`；支持 `VITE_API_BASE` 与 `VITE_WS_URL` 指向独立后端地址（默认同源 `/api` 与 `/ws`，由 Vite 开发代理或 Nginx 反代转发）。不使用 vue-router，按 `location.pathname` 解析 `/` 与 `/r/{code}`。

### 5.1 页面

1. 大厅页 `/` 与 `/r/{code}`：昵称输入、房间码生成/粘贴、实时查询 `GET /api/rooms/{code}` 显示在线人数与满员状态；进房前麦克风设备选择与实时声浪试音条、语音模式预设（自由麦 / 语音激活 / 按住说话）及仅收听开关。
2. 房间页（Discord / KOOK 风格暗色界面）：
   - 顶栏：房间号、在线人数徽章、连接状态与基于 `pc.getStats()` 的实时网络遥测（RTT 延迟 ms、丢包率、下行/上行码率）、复制邀请链接、聊天面板开关、设置弹窗、退出。
   - 主区：成员卡片网格（彩色头像 + 说话绿色光环动效、房主皇冠/静音/拒听标识、单人音量滑块 0–200% 且记忆偏好、房主踢人与静音他人）与可收起右侧文字聊天栏（含系统进出提示与文字消息）。
   - 底部控制坞：麦克风开关、拒听开关、语音模式切换、VAD 实时声浪条与阈值线、可自定义按住说话快捷键、设备快捷选择与提示音开关。

### 5.2 会话接口

```ts
interface RoomSession {
  join(room: string, nick: string): Promise<void>
  leave(): void
  setMuted(on: boolean): void
  setDeafen(on: boolean): void
  kick(id: string): void
  muteOther(id: string, on: boolean): void
  /** 仅收听成员中途开麦：接入麦克风轨、改为 sendrecv 并发起重协商。 */
  startMicrophone(track: MediaStreamTrack): Promise<void>
  /** 更换麦克风设备：只替换发送轨，不触发协商。 */
  replaceMicTrack(track: MediaStreamTrack): Promise<void>
  on(event: 'participants' | 'track' | 'state', cb: (payload: unknown) => void): () => void
}
```

v1 只有 `SfuSession` 一个实现。

### 5.3 音频

- 采集约束：`{ audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true, channelCount: 1 } }`，编码为 Opus。点击「加入」时先完成麦克风采集再发 `join`，避免系统权限弹窗耗时触发服务端 `4008` 超时。
- 播放：每路远端流（`StreamID` 为对方成员 ID）**同时**挂载到一个隐藏的 `<audio muted autoplay playsinline>` 元素（确保 Chromium 正常拉流解码并维持硬件回声消除参考信号）和 `MediaStreamAudioSourceNode → GainNode（单人音量）→ AudioContext.destination`。
- 拒听（`deafen`）：本地将所有远端 `GainNode` 增益置 `0`（不暂停 `AudioContext`，以免本地检测与提示音失效）并自动关闭麦克风；取消拒听时恢复远端收听，麦克风保持静音需手动开启以防意外漏麦。
- 说话指示与语音激活（VAD）：对未门控的原始本地音轨（如 `clone()` 独立分支或 `AudioWorklet`）及每路远端音轨计算 RMS；说话指示在超过阈值时高亮，停止后保持 300 ms。语音激活模式提供灵敏度阈值滑块，利用 `AudioWorklet`（禁止使用会在后台标签页降频为 0 fps 的 `requestAnimationFrame`）在低于门限且超过 300 ms 保持期时将发送端 `micTrack.enabled` 置 `false`，高于门限时立即置回 `true`。
- 语音激活与按住说话只改变 `micTrack.enabled`，不发送 `mute`；`mute` 仅表示用户的麦克风开关状态。
- 按住说话：按住设定键（默认 `Space`，仅页面聚焦且焦点不在输入框时有效，并阻止默认滚动/按钮触发）把发送端 `micTrack.enabled` 置 `true`，松开置 `false`。
- 提示音：成员加入、离开以及自己静音/拒听切换时，通过 `AudioContext` 播放轻量本地提示音，便于玩家切到全屏游戏时感知状态变化。
- 设备切换：输入设备通过 `sender.replaceTrack()` 切换（不触发协商），切换后立即对旧 `MediaStreamTrack` 调用 `stop()` 释放系统占用指示灯；支持输出设备切换时使用 `AudioContext.setSinkId()`（Safari/Firefox 不支持时隐藏或降级提示）。
- iOS 与 Safari：在「加入」的点击回调里创建并 `resume()` AudioContext。
- 收到针对自己的 `participant-update` 且 `muted` 为 `true` 时，把本地麦克风同步为关闭。
- `navigator.mediaDevices.getUserMedia` 不可用时显示「请用 Chrome、Edge 或 Safari 打开」。

### 5.4 信令处理

- 信令消息按到达顺序串行处理，保证 `setRemoteDescription` 不并发；同时实现客户端侧 polite peer 回滚逻辑以处理重协商碰撞。
- 等待 ICE 收集完成时，在拿到首个非空 candidate 后最多等待 800 ms 即发出 SDP。

### 5.5 状态机与重连

- 状态：`idle → connecting → connected`；WebSocket 意外关闭进入 `reconnecting`，成功后回到 `connected`，失败 5 次进入 `disconnected`；用户点「退出」或收到 `kicked` 进入 `left`。刷新页面回到 `/r/{code}` 页面，由用户点击「加入」重新连入（满足浏览器自动播放手势限制）。
- 触发重连的关闭码为 1001、4000、4008 以及网络错误；4003 与 4009 不重连。
- 重连间隔为 1、2、4、8、10 s 并附加 ±25% 随机抖动（jitter，避免服务重启时惊群），最多 5 次；每次新建 PeerConnection，沿用 `sessionStorage` 中的 `session`。

## 6. 配置

| 环境变量 | 默认值 | 说明 |
|---|---|---|
| `VOICEBOX_DOMAIN` | 空 | 公网域名；用于 ACME 证书与默认 Origin 校验 |
| `VOICEBOX_CORS_ORIGINS` | 空 | 允许跨域的前端 Origin 列表（逗号分隔，如 `https://app.example.com,http://localhost:5173`）；优先于 `VOICEBOX_DOMAIN` |
| `VOICEBOX_TLS` | `auto` | TLS 模式：`auto`（自动选择证书/ACME/HTTP）、`cert`（指定证书）、`acme`（ACME 签发）、`off`（明文 HTTP，保留 Origin 校验用于反代后） |
| `VOICEBOX_ACME_EMAIL` | 空 | ACME 账户邮箱 |
| `VOICEBOX_ACME_CACHE_DIR` | `/var/lib/voicebox/certs` | `autocert.DirCache` 证书缓存目录，容器部署须持久化挂载 |
| `VOICEBOX_LISTEN` | `:443` | HTTPS / HTTP 监听地址 |
| `VOICEBOX_HTTP_LISTEN` | `:80` | HTTP 监听地址：跳转 HTTPS、ACME HTTP-01 验证 |
| `VOICEBOX_CERT_FILE` | 空 | 证书文件 |
| `VOICEBOX_KEY_FILE` | 空 | 私钥文件 |
| `VOICEBOX_UDP_PORT` | `8443` | 媒体 UDP 端口 |
| `VOICEBOX_NAT_1TO1_IP` | 空 | 公网 IP 不在网卡上时填写（如阿里云、腾讯云 ECS） |
| `VOICEBOX_MAX_ROOM_SIZE` | `8` | 每房人数上限 |
| `VOICEBOX_MAX_ROOMS` | `100` | 房间数上限 |
| `VOICEBOX_JOIN_RATE` | `10` | 单 IP 每分钟入房次数上限 |
| `VOICEBOX_TRUST_PROXY` | `false` | 处于可信反向代理后时设为 `true`，限流读取 `X-Forwarded-For` |

TLS 模式（默认 `VOICEBOX_TLS=auto`）：

1. `VOICEBOX_TLS=off`：明文 HTTP，只监听 `VOICEBOX_LISTEN`；若配置了 `VOICEBOX_DOMAIN` 仍严格校验 Origin（用于 TLS 反向代理之后），`VOICEBOX_DOMAIN` 为空时不校验 Origin（用于本地开发）。
2. `VOICEBOX_TLS=cert` 或（`auto` 且 `VOICEBOX_CERT_FILE` 与 `VOICEBOX_KEY_FILE` 齐全）：使用指定证书。
3. `VOICEBOX_TLS=acme` 或（`auto` 且 `VOICEBOX_DOMAIN` 非空）：ACME 自动签发（使用 `VOICEBOX_ACME_CACHE_DIR` 缓存）。
4. 其余情况（`auto` 且未配置证书与域名）：回落为模式 1 的明文 HTTP。

## 7. 健壮性与安全

### 7.1 超时与清理

| 场景 | 处理 |
|---|---|
| WebSocket 60 s 内无消息与 Pong | 以 1001 关闭，移除成员 |
| 加入后 30 s 未完成发布协商 | 以 4008 关闭，移除成员 |
| ICE 进入 `failed` | 以 4000 关闭该成员 WebSocket，移除成员 |
| 服务器协商等待 answer 超过 10 s | 以 4000 关闭，移除成员 |
| 房间为空 | 从 Registry 删除 |
| 服务器进程退出 | 以 1001 关闭全部 WebSocket 后退出 |

服务器每 20 s 发送 WebSocket 控制帧 Ping，并在 `SetPongHandler` 中刷新 60 s 读超时（客户端后台切游戏时 JS 定时器可能被节流，依赖浏览器原生 Pong 保活）。

### 7.2 限流与上限

每房人数、房间总数、单 IP 入房频率由第 6 节配置控制；单条 WebSocket 消息上限 16 KB。

### 7.3 权限

- `kick` 与带 `id` 的 `mute` 只允许房主执行，由服务端校验。
- 房主静音他人通过 `SetMuted` 停止转发，属于「软静音」（对方后续可自行点击开麦解除）。
- `deafen(true)` 由服务端 `SetDeafened` 停发下行 RTP 且联动闭麦。
- 配置 `VOICEBOX_DOMAIN` 时，WebSocket 的 `Origin` 必须与之一致。
- 全站 HTTPS 与 WSS；媒体使用 WebRTC 自带的 DTLS-SRTP。

### 7.4 日志

`log/slog` 以 JSON 输出到 stdout，记录入房、离房、协商失败、ICE 状态变化与被踢事件，字段包含 `room` 与 `peer`。

## 8. 测试

| 层级 | 内容 |
|---|---|
| Go 单元 | `room`：加入、离开、房主顺延、人数与房间上限、同 `session` 顶替保留顺位与房主、同 `session` 离开后 60 s 内重新加入沿用顺位、`SetMuted`/`SetDeafened` 原子状态与拒听联动闭麦。`signal`：消息校验、消息顺序、`HandleClosed` 忽略已顶替的旧会话、用假 `sfu.Engine` 验证加入、踢人权限、房间满员、关闭码。协商队列：用假 PeerConnection 验证在途期间多次变更合并为一次 offer、glare 时忽略客户端 offer 且 `MarkReadyAndSubscribe` 后才发服务端 offer |
| Go 集成 | 进程内用 pion PeerConnection 模拟「1 个发布者 + 2 个订阅者」接入真实 `sfu.Engine`：两路订阅者都收到发布者的 RTP；中途加入的成员收到既有音轨；成员离开后其他成员协商出新 SDP 且不再收到该成员的 RTP；房主静音后订阅者收不到 RTP 且恢复后序列号连续；拒听成员收不到下行 RTP 而同房其他订阅者正常收听；`recvonly` 仅收听成员中途发重协商 offer 后其余订阅者可正常收听 |
| 浏览器 E2E | Playwright + Chromium（`--use-fake-device-for-media-stream` 假麦克风）：两个页面进同一房间，用 `getStats()` 断言各自收到对方的 inbound-rtp 包；断开其中一页 WebSocket 模拟闪断后自动重连并恢复；刷新其中一页回到加入页再点击加入，沿用 `session` 与原顺位且无残留幽灵成员；房主踢人后被踢页显示已移出 |
| 人工验收 | 家用宽带与手机热点两台真实设备，核对第 1 节验收标准 1–3 |

## 9. 部署

1. 后端构建：`make build-backend`（纯 `go build ./cmd/voicebox` 产出 `bin/voicebox`，不依赖 Node/前端）。`deploy/Dockerfile.backend` 构建纯后端镜像。
2. 前端构建：`make build-frontend` 构建 `web/dist/`。`deploy/Dockerfile.frontend` 使用 Nginx 托管静态资源并按 [nginx.conf](deploy/nginx.conf) 将 `/api`、`/ws`、`/healthz` 反代至后端（也可直接托管至 CDN 并配置 `VOICEBOX_CORS_ORIGINS`）。
3. 编排运行：`deploy/docker-compose.yml` 包含 `backend`（`network_mode: host` 避开 `docker-proxy` UDP 损耗并保留真实客户端 IP）与 `frontend`（Nginx 静态与反代）。
4. 网络：域名 A 记录指向服务器；安全组开放 HTTP/HTTPS 端口与 `VOICEBOX_UDP_PORT`/udp。
5. 云主机：公网 IP 不在网卡上时设置 `VOICEBOX_NAT_1TO1_IP`。
6. 备案：域名指向境内服务器时 HTTPS 域名需完成 ICP 备案；部署在香港或其他地区时媒体多一跳，约增加 40–80 ms。
7. 规格：2 核 2 GB，按流量计费并设置带宽上限。200 人同时在线（5 人一房）时服务器出口约 29 Mbps。
8. 升级：后端重启会断开全部房间，客户端依据 1001 带随机抖动自动重连回原房间；纯前端界面发版只需更新静态容器/CDN，不中断语音。

## 10. 扩展口子

| 方向 | 预留方式 |
|---|---|
| P2P 直连 | 前端只依赖 `RoomSession` 接口，音轨来源对 UI 透明；`joined.iceServers` 已下发，填入 STUN 与 TURN 后可新增直连实现 |
| 多节点 | 状态只在单个房间内，信令层按房间码一致性哈希路由即可水平扩展 |
| 文字聊天 | 复用同一条 PeerConnection 的 DataChannel，信令协议不变 |
| 录音、机器人、语音识别 | 在转发协程处增加 `Sink` 接口，旁路一份 Opus RTP |
| 视频、屏幕共享 | 同一 `sfu.Engine` 增加视频音轨的转发 |
| 账号体系、Prometheus 指标 | 在 `Hub` 与 `httpapi` 上扩展 |
