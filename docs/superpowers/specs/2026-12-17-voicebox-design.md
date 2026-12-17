# voicebox 设计文档

开黑语音房：浏览器客户端 + 单个 Go 服务端（信令 + SFU 媒体转发）。本文描述 v1。

## 1. 目标与验收

**产品**：朋友点开邀请链接进入同一房间即可语音，免登录。

**规模假设**：每房 2–6 人（硬上限 8），长期并发低于 200 人。

**验收标准**

1. 两个处于不同网络（家庭宽带、手机热点）的浏览器进入同一房间后 3 s 内互相可听。
2. 一方短暂断网后自动重连，另一方在 15 s 内恢复收听。
3. 房主踢人后，被踢者 3 s 内离房且不再收到媒体。
4. 单元测试、集成测试、浏览器 E2E 全部通过。
5. 单个二进制在一台 2 核 2 GB 云主机上以 HTTPS 运行。

**v1 功能**：邀请链接进房、昵称、语音激活、按住说话、静音、拒听、设备选择、单人音量、说话指示、房主踢人与静音他人、断线重连、仅收听模式。

## 2. 架构

```
        HTTPS 页面 + WSS 信令                UDP · SRTP 音频
浏览器 A ───────────────────┐              ┌────────────────── 浏览器 B
浏览器 C ───────────────────┤  Go voicebox ├────────────────── 浏览器 D
                            │ 信令·房间·转发│
                            └──────────────┘
```

1. 单个 Go 二进制 `voicebox`（模块名 `voicebox`），前端构建产物经 `go:embed` 打入二进制。
2. 媒体拓扑为 SFU：每个浏览器与服务器建立 1 条 PeerConnection，上行自己的麦克风音轨，下行其他成员的音轨。服务器不解码，原样转发 RTP。
3. 端口：443/tcp（HTTPS 页面 + WSS 信令）、80/tcp（ACME 验证与 HTTPS 跳转）、`VOICEBOX_UDP_PORT`/udp（全部媒体经 UDPMux 共用一个端口）。
4. 状态全部在内存：房间为空即删除，无数据库。

**技术栈**：Go 1.27、pion/webrtc v4、gorilla/websocket、`golang.org/x/crypto/acme/autocert`、`log/slog`；前端 Vue 3 + TypeScript + Vite；E2E 用 Playwright。

## 3. 服务端

### 3.1 目录

```
cmd/voicebox/main.go   配置、日志、HTTP 服务启动
internal/config/       环境变量配置
internal/room/         房间与成员的纯逻辑
internal/sfu/          PeerConnection 生命周期、音轨转发、协商队列
internal/signal/       信令消息、Hub、WebSocket 会话
internal/httpapi/      路由：静态页面、/healthz、/ws
web/                   前端源码；embed.go 将 dist/ 嵌入
deploy/                Dockerfile、docker-compose.yml
```

### 3.2 room

纯逻辑，不依赖 WebRTC。

```go
type Participant struct {
    ID, Nickname    string
    Muted, Deafened bool
}

// Join：房间不存在则创建；同一 sessionID 已在房间内时先移除旧成员再加入。
// 返回房间供广播使用；房间为空时从 Registry 删除。
func (r *Registry) Join(roomID, sessionID string, p Participant) (*Room, error)
func (r *Registry) Leave(roomID, id string) (room *Room, err error)
func (r *Registry) Update(roomID, id string, muted, deafened bool) (*Room, error)
func (r *Room) HostID() string
func (r *Room) Participants() []Participant
```

规则：

- 房主是房间内最早加入且仍在的成员；房主离开时按加入顺序顺延。
- 每房人数上限与房间总数上限在此强制执行，超出返回错误。

### 3.3 sfu

```go
type Engine interface {
    AddPeer(roomID, peerID string, sendOffer func(sdp string)) error
    RemovePeer(roomID, peerID string) error
    HandleOffer(roomID, peerID, sdp string) (answer string, err error)
    HandleAnswer(roomID, peerID, sdp string) error
    SetMuted(roomID, peerID string, muted bool) error
}

// New 返回 Engine 的实现；ICE 进入 failed 时调用 onClosed。
func New(cfg Config, onClosed func(roomID, peerID string)) (Engine, error)
```

- 每个 Peer 持有 1 个 `webrtc.PeerConnection`。媒体引擎注册默认编解码器，拦截器使用 `RegisterDefaultInterceptors`（NACK 缓冲重传与 RTCP 接收报告）。
- **Peer 状态**：`joining`（已建 PeerConnection，等待客户端的发布 offer）→ `ready`（已回复 answer）。只有 `ready` 的 Peer 会被订阅。
- **发布**：`OnTrack` 触发时为该成员创建 1 个 `TrackLocalStaticRTP`（ID 为成员 ID，StreamID 为房间码），启动转发协程 `ReadRTP → WriteRTP`；同一 SSRC 重复触发时忽略。随后把该音轨 `AddTrack` 到房间内其他所有 `ready` Peer 并触发协商。
- **订阅既有音轨**：Peer 进入 `ready` 时，把房间内已发布的全部音轨 `AddTrack` 到它的 PeerConnection 并触发协商。
- **移除**：`RemovePeer` 停止转发协程、关闭 PeerConnection，并在其他每个 Peer 上 `RemoveTrack` 后触发协商。
- **静音**：`SetMuted(true)` 让转发协程丢弃 RTP（继续读取以维持流），`SetMuted(false)` 恢复转发。
- **协商队列**：每个 Peer 同一时刻只有 1 个服务器发起的 offer 在途。流程：置 pending → 取 pending → `CreateOffer` → `SetLocalDescription` → 等 ICE 收集完成 → `sendOffer(sdp)` → 等 answer（10 s 超时，超时调用 `onClosed`）。在途期间的新变更合并为下一轮。
- **连接配置**：ICE 经 UDPMux 监听 `VOICEBOX_UDP_PORT`；配置了 `VOICEBOX_NAT_1TO1_IP` 时用 `SetNAT1To1IPs` 把 host 候选改写为公网 IP。ICE 进入 `failed` 时调用 `onClosed`；Hub 对 `onClosed` 幂等处理，成员已不在房间时忽略。

### 3.4 signal

```go
type Session interface {
    Send(msg OutMessage)
    Close(code int, reason string)
}

type Hub struct{ /* rooms, engine, sessions */ }

func NewHub(rooms *room.Registry, engine sfu.Engine, limits Limits) *Hub
func (h *Hub) HandleMessage(s Session, raw []byte)
func (h *Hub) HandleClosed(s Session)
```

Hub 按消息调用 `room` 与 `sfu.Engine`，把房间事件推给相关 Session。WebSocket 会话实现 `Session`，负责读写泵与心跳。

### 3.5 httpapi

- `GET /`、`GET /r/{code}` 与静态资源来自嵌入的前端产物；未匹配的路径回退到 `index.html`。
- `GET /healthz` 返回 200。
- `GET /ws` 升级为 WebSocket；`CheckOrigin` 只放行 `VOICEBOX_DOMAIN` 对应的 Origin。

## 4. 信令协议

WebSocket + JSON 扁平对象，`type` 字段区分。双方都在 ICE 收集完成后才发送 SDP，因此没有 candidate 消息。客户端只在加入时发送一次 offer，其余协商均由服务器发起。

### 4.1 消息

客户端 → 服务端：

| type | 字段 | 说明 |
|---|---|---|
| `join` | `room`, `nick`, `session` | 必须是连接后的第一条消息 |
| `offer` | `sdp` | 发布 offer：含麦克风音轨，或仅收听时为 recvonly |
| `answer` | `sdp` | 回复服务器的订阅 offer |
| `mute` | `on`，可选 `id` | 省略 `id` 表示自己；带 `id` 为房主静音他人 |
| `deafen` | `on` | 自己拒听 |
| `kick` | `id` | 房主操作 |
| `ping` | 无 | 心跳 |

服务端 → 客户端：

| type | 字段 | 说明 |
|---|---|---|
| `joined` | `self`, `host`, `participants`, `iceServers`, `maxParticipants` | `participants` 为其他成员；`iceServers` 固定为 `[]` |
| `participant-joined` | `participant` | 发给房间内其他成员 |
| `participant-left` | `id` | |
| `participant-update` | `id`, `muted`, `deafened` | 发给全体 |
| `host-changed` | `host` | |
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
| `invalid-state` | `joining` 阶段收到 `answer`，`ready` 之后再次收到 `offer`，或 ICE 协商状态不允许 |

### 4.3 字段规则

- `room`：`^[A-Z2-7]{10}$`，服务端转大写后匹配。
- `nick`：去除首尾空白与控制字符后为 1–24 个字符。
- `session`：UUID，由客户端生成并保存在 `sessionStorage`。
- 成员 `id`：服务端生成的 8 位 `[a-z0-9]` 串，房间内唯一。

### 4.4 加入流程

新成员 Q 加入已有成员 P 的房间：

1. Q → 服务器：`join{room, nick, session}`。服务器执行 `room.Join` 与 `engine.AddPeer(Q)`。
2. Q ← 服务器：`joined{self, host, participants: [P]}`；P ← 服务器：`participant-joined{Q}`。
3. Q：`addTrack(麦克风)` 后 `createOffer`；仅收听时 `addTransceiver('audio', {direction: 'recvonly'})` 后 `createOffer`。等 ICE 收集完成。
4. Q → 服务器：`offer{sdp}`。服务器 `engine.HandleOffer(Q)`：Q 进入 `ready`，订阅 P 的音轨并触发协商。
5. Q ← 服务器：`answer{sdp}`，随后 `offer{sdp}`（P 的音轨）。Q → 服务器：`answer{sdp}`。Q 的 `ontrack` 触发后播放 P。
6. 服务器：Q 的 ICE 连通后 `OnTrack` 触发，P 的 Peer `AddTrack`（Q 的音轨）并触发协商。
7. P ← 服务器：`offer{sdp}`（Q 的音轨）。P → 服务器：`answer{sdp}`。P 的 `ontrack` 触发后播放 Q。

### 4.5 离开流程

成员 P 离开（WebSocket 关闭、ICE 失败、被踢、加入超时、被同 session 的新连接顶替）：

1. Hub 执行 `room.Leave(P)` 与 `engine.RemovePeer(P)`，关闭 P 的 WebSocket。
2. Engine 停止 P 的转发；其他 Peer `RemoveTrack` 并触发协商。
3. 其他成员收到 `participant-left{id: P}`；房主变化时另发 `host-changed`。

### 4.6 WebSocket 关闭码

| code | 含义 | 客户端行为 |
|---|---|---|
| 1001 | 服务器关闭或心跳超时 | 自动重连 |
| 4000 | 媒体连接失败或协商等待 answer 超时 | 自动重连 |
| 4008 | 加入后 30 s 内未完成发布协商 | 自动重连 |
| 4003 | 被房主移出（先收到 `kicked`） | 停留在已移出页面 |
| 4009 | 被同一 `session` 的新连接顶替 | 该连接静默结束 |

## 5. 前端

Vue 3 + TypeScript + Vite，构建产物输出到 `web/dist/`。不使用 vue-router，按 `location.pathname` 解析 `/` 与 `/r/{code}`。

### 5.1 页面

1. 首页 `/`：昵称输入；「创建房间」生成 10 位房间码并跳转 `/r/{code}`；或输入房间码加入。
2. `/r/{code}`：显示房间码与昵称输入，点击「加入」进入房间页。
3. 房间页：成员卡片（昵称、说话高亮、静音与拒听图标、单人音量、房主可踢人与静音他人）；底部操作栏（麦克风开关、拒听、按住说话模式与按键、设备选择、复制邀请链接、退出）。

### 5.2 会话接口

```ts
interface RoomSession {
  join(room: string, nick: string): Promise<void>
  leave(): void
  setMuted(on: boolean): void
  setDeafen(on: boolean): void
  kick(id: string): void
  muteOther(id: string, on: boolean): void
  on(event: 'participants' | 'track' | 'state', cb: (payload: unknown) => void): () => void
}
```

v1 只有 `SfuSession` 一个实现。

### 5.3 音频

- 采集约束：`{ audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true, channelCount: 1 } }`，编码为浏览器默认的 Opus。
- 播放：每路远端音轨经 `MediaStreamAudioSourceNode → GainNode（单人音量）→ AudioContext.destination`。
- 说话指示：对本地和每路远端音轨挂 `AnalyserNode`，RMS 超过阈值即高亮，停止后保持 300 ms。
- 按住说话：按住设定键（默认 `Space`，页面聚焦时有效）把麦克风轨 `enabled` 置 true，松开置 false。
- 设备切换：`sender.replaceTrack()`，不触发协商。
- iOS 与 Safari：在「加入」的点击回调里创建并 `resume()` AudioContext。
- 收到针对自己的 `participant-update` 且 `muted` 为 true 时，把本地麦克风同步为关闭。
- `navigator.mediaDevices.getUserMedia` 不可用时显示「请用 Chrome、Edge 或 Safari 打开」。

### 5.4 信令处理

- 信令消息按到达顺序串行处理，保证 `setRemoteDescription` 不并发。
- 客户端只在加入时发一次 `offer`，并等 ICE 收集完成后才发送 SDP。

### 5.5 状态机与重连

- 状态：`idle → connecting → connected`；WebSocket 意外关闭进入 `reconnecting`，成功后回到 `connected`，失败 5 次进入 `disconnected`；用户点「退出」或收到 `kicked` 进入 `left`。
- 触发重连的关闭码为 1001、4000、4008 以及网络错误；4003 与 4009 不重连。
- 重连间隔为 1、2、4、8、10 s，最多 5 次；每次新建 PeerConnection，沿用 `sessionStorage` 中的 `session`。

## 6. 配置

| 环境变量 | 默认值 | 说明 |
|---|---|---|
| `VOICEBOX_DOMAIN` | 空 | 公网域名；用于 ACME 证书与 WebSocket Origin 校验 |
| `VOICEBOX_ACME_EMAIL` | 空 | ACME 账户邮箱 |
| `VOICEBOX_LISTEN` | `:443` | HTTPS 监听地址 |
| `VOICEBOX_HTTP_LISTEN` | `:80` | HTTP 监听地址：跳转 HTTPS、ACME HTTP-01 验证 |
| `VOICEBOX_CERT_FILE` | 空 | 证书文件 |
| `VOICEBOX_KEY_FILE` | 空 | 私钥文件 |
| `VOICEBOX_UDP_PORT` | `8443` | 媒体 UDP 端口 |
| `VOICEBOX_NAT_1TO1_IP` | 空 | 公网 IP 不在网卡上时填写（如阿里云、腾讯云 ECS） |
| `VOICEBOX_MAX_ROOM_SIZE` | `8` | 每房人数上限 |
| `VOICEBOX_MAX_ROOMS` | `100` | 房间数上限 |
| `VOICEBOX_JOIN_RATE` | `10` | 单 IP 每分钟入房次数上限 |

TLS 模式：

1. `VOICEBOX_CERT_FILE` 与 `VOICEBOX_KEY_FILE` 齐全：使用指定证书。
2. 否则 `VOICEBOX_DOMAIN` 非空：ACME 自动签发。
3. 两者都为空：明文 HTTP，只监听 `VOICEBOX_LISTEN`，不校验 Origin；用于本地开发或位于已有 TLS 反向代理之后。

## 7. 健壮性与安全

### 7.1 超时与清理

| 场景 | 处理 |
|---|---|
| WebSocket 60 s 内无消息 | 以 1001 关闭，移除成员 |
| 加入后 30 s 未完成发布协商 | 以 4008 关闭，移除成员 |
| ICE `failed` 或 `closed` | 以 4000 关闭该成员 WebSocket，移除成员 |
| 服务器协商等待 answer 超过 10 s | 以 4000 关闭，移除成员 |
| 房间为空 | 从 Registry 删除 |
| 服务器进程退出 | 以 1001 关闭全部 WebSocket 后退出 |

服务器每 20 s 发送 WebSocket Ping。

### 7.2 限流与上限

每房人数、房间总数、单 IP 入房频率由第 6 节配置控制；单条 WebSocket 消息上限 16 KB。

### 7.3 权限

- `kick` 与带 `id` 的 `mute` 只允许房主执行，由服务端校验。
- 房主静音他人通过 `SetMuted` 停止转发，由服务器强制执行。
- WebSocket 的 `Origin` 必须与 `VOICEBOX_DOMAIN` 一致。
- 全站 HTTPS 与 WSS；媒体使用 WebRTC 自带的 DTLS-SRTP。

### 7.4 日志

`log/slog` 以 JSON 输出到 stdout，记录入房、离房、协商失败、ICE 状态变化与被踢事件，字段包含 `room` 与 `peer`。

## 8. 测试

| 层级 | 内容 |
|---|---|
| Go 单元 | `room`：加入、离开、房主顺延、人数与房间上限、同 session 顶替。`signal`：消息校验、消息顺序、用假 `sfu.Engine` 验证加入、踢人权限、房间满员、关闭码。协商队列：用假 PeerConnection 验证在途期间多次变更合并为一次 offer |
| Go 集成 | 进程内用 pion PeerConnection 模拟「1 个发布者 + 2 个订阅者」接入真实 `sfu.Engine`：两路订阅者都收到发布者的 RTP；中途加入的成员收到既有音轨；成员离开后其他成员协商出新 SDP 且不再收到该成员的 RTP；房主静音后订阅者收不到 RTP |
| 浏览器 E2E | Playwright + Chromium（`--use-fake-device-for-media-stream` 假麦克风）：两个页面进同一房间，用 `getStats()` 断言各自收到对方的 inbound-rtp 包；刷新其中一页后自动重连并恢复；房主踢人后被踢页显示已移出 |
| 人工验收 | 家用宽带与手机热点两台真实设备，核对第 1 节验收标准 1–3 |

## 9. 部署

1. 构建：`make build` 先构建前端再 `go build`，产出单个二进制。`deploy/Dockerfile` 为多阶段构建：Node 构建前端，Go 构建服务端，运行镜像只含二进制。
2. 运行：`deploy/docker-compose.yml`，或直接运行 `./voicebox`。日志输出到 stdout，`/healthz` 供探活。
3. 网络：域名 A 记录指向服务器；安全组开放 80/tcp、443/tcp 与 `VOICEBOX_UDP_PORT`/udp。
4. 云主机：公网 IP 不在网卡上时设置 `VOICEBOX_NAT_1TO1_IP`。
5. 备案：域名指向境内服务器时 HTTPS 域名需完成 ICP 备案；部署在香港或其他地区时媒体多一跳，约增加 40–80 ms。
6. 规格：2 核 2 GB，按流量计费并设置带宽上限。200 人同时在线（5 人一房）时服务器出口约 29 Mbps。
7. 升级：重启会断开全部房间，客户端依据 1001 自动重连回原房间。

## 10. 扩展口子

| 方向 | 预留方式 |
|---|---|
| P2P 直连 | 前端只依赖 `RoomSession` 接口，音轨来源对 UI 透明；`joined.iceServers` 已下发，填入 STUN 与 TURN 后可新增直连实现 |
| 多节点 | 状态只在单个房间内，信令层按房间码一致性哈希路由即可水平扩展 |
| 文字聊天 | 复用同一条 PeerConnection 的 DataChannel，信令协议不变 |
| 录音、机器人、语音识别 | 在转发协程处增加 `Sink` 接口，旁路一份 Opus RTP |
| 视频、屏幕共享 | 同一 `sfu.Engine` 增加视频音轨的转发 |
| 账号体系、Prometheus 指标 | 在 `Hub` 与 `httpapi` 上扩展 |
