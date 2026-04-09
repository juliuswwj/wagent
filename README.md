# WAgent

多 AI Agent 与文件音视频管理系统。Go 服务端 + Flutter 全端客户端 + Go CLI 客户端。

## 架构

```
┌──────────────┐    WebSocket/REST     ┌──────────────┐
│ Flutter 客户端 │◄────────────────────►│   Go 服务端    │
│ Web/Android/  │                      │              │
│ iOS/Linux     │                      │  ┌────────┐  │
└──────────────┘                      │  │ Agent  │  │──► LLM (Claude/GPT/Ollama)
                                      │  │ Loop   │  │
┌──────────────┐    WebSocket/REST     │  └────────┘  │──► MCP Tools (stdio/unix/http)
│   Go CLI      │◄────────────────────►│              │
│               │                      │  SQLite      │
└──────────────┘                      │  Redis(可选)  │
                                      └──────────────┘
```

## 功能

- **多 AI Agent 通道** — 每个频道可配置独立的 LLM 和 MCP 工具，支持流式回复
- **多 LLM 支持** — Anthropic Claude、OpenAI GPT、Ollama 本地模型
- **MCP 工具调用** — stdio/unix socket/HTTP 三种传输方式
- **文件管理** — 浏览、读写、重命名、移动、删除，权限控制 + 路径穿越防护
- **媒体流** — HTTP Range 请求，支持视频/音频在线播放和拖拽
- **多设备同步** — Redis Pub/Sub 多实例同步，无 Redis 时自动降级为本地广播
- **OAuth2 认证** — Google 登录 + JWT，角色权限 (admin/user/viewer)
- **照片同步** — 移动端自动扫描相册，分块上传，去重追踪

## 项目结构

```
server/          Go 服务端 (chi + WebSocket + SQLite)
client/          Flutter 客户端 (Web/Android/iOS/Linux/macOS/Windows)
cli/             Go CLI 客户端 (cobra)
```

## 快速开始

### 服务端

```bash
cd server
cp config.yaml config-local.yaml
# 编辑 config-local.yaml 填入 OAuth2 和 LLM API Key

go build -o wagent-server ./cmd/server/
WAGENT_CONFIG=config-local.yaml ./wagent-server
```

服务端启动在 `http://localhost:8080`，Redis 不可用时自动降级。

### CLI 客户端

```bash
cd cli
go build -o wagent ./cmd/wagent/

# 登录
./wagent login --server http://localhost:8080 --token <JWT>

# 基本操作
./wagent me
./wagent channel list
./wagent channel create --name "my-channel" --llm Claude
./wagent chat <channel-id>          # 交互式聊天
./wagent history <channel-id>

# 文件操作
./wagent file roots
./wagent file ls /data/documents
./wagent file cat /data/documents/readme.md
./wagent upload local.txt /data/documents/remote.txt
./wagent download /data/documents/remote.txt local.txt
```

### Flutter 客户端

```bash
cd client
flutter pub get
flutter run               # 调试运行
flutter build apk         # Android APK
flutter build web         # Web
flutter build linux       # Linux 桌面
```

### Docker

```bash
docker build -t wagent-server .
docker run -p 8080:8080 -v ./data:/data wagent-server
```

## 配置

`server/config.yaml`:

```yaml
server:
  host: "0.0.0.0"
  port: 8080

auth:
  google:
    client_id: "${GOOGLE_CLIENT_ID}"
    client_secret: "${GOOGLE_CLIENT_SECRET}"
    redirect_url: "http://localhost:8080/auth/callback"
  jwt_secret: "${JWT_SECRET}"
  jwt_expiry: "24h"

database:
  path: "wagent.db"

redis:
  addr: "localhost:6379"    # 可选，不可用时自动降级

llm:
  - name: "Claude"
    type: "anthropic"
    api_key: "${ANTHROPIC_API_KEY}"
    model: "claude-sonnet-4-20250514"
  - name: "GPT-4"
    type: "openai"
    api_key: "${OPENAI_API_KEY}"
    model: "gpt-4o"
  - name: "Local"
    type: "ollama"
    base_url: "http://localhost:11434"
    model: "llama3"

files:
  roots:
    - name: "Documents"
      path: "/data/documents"
    - name: "Media"
      path: "/data/media"
```

## WebSocket 协议

连接：`ws://host/ws?token=<JWT>`

消息格式：
```json
{
  "id": "uuid",
  "type": "chat|file|system|ack",
  "action": "send|reply|browse|read|write|...",
  "channel_id": "string",
  "payload": {},
  "ts": 1234567890
}
```

| type | action | 方向 | 说明 |
|------|--------|------|------|
| chat | send | C→S | 发送消息到 agent 通道 |
| chat | reply | S→C | Agent 流式回复 (streaming + done) |
| chat | history | C↔S | 拉取历史消息 |
| file | roots | C↔S | 列出文件根目录 |
| file | browse | C↔S | 浏览目录 |
| file | read | C↔S | 读取文件（分块） |
| file | write | C→S | 写入文件（分块） |
| file | rename | C→S | 重命名 |
| file | move | C→S | 批量移动 |
| file | delete | C→S | 批量删除 |
| system | error | S→C | 错误通知 |

## CI/CD

GitHub Actions 自动构建：

**CI** (push/PR) — Go 测试 + 服务端/CLI 多平台编译 + Flutter 分析/Android APK/Web/Linux

**Release** (tag `v*`) — 构建全部交付物并创建 GitHub Release：
- `wagent-server-{linux,darwin,windows}-{amd64,arm64}`
- `wagent-{linux,darwin,windows}-{amd64,arm64}` (CLI)
- `app-release.apk` (Android)
- `wagent-web.tar.gz`
- `wagent-linux-desktop.tar.gz`

## 技术栈

| 组件 | 技术 |
|------|------|
| 服务端 | Go, chi, nhooyr.io/websocket, modernc.org/sqlite, go-redis |
| CLI | Go, cobra, nhooyr.io/websocket, fatih/color |
| 客户端 | Flutter, Riverpod, go_router, video_player, just_audio |
| 认证 | OAuth2 (Google) + JWT (HS256) |
| 存储 | SQLite (WAL) + Redis (可选) |
| CI/CD | GitHub Actions, Docker |

## License

MIT
