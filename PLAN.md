# WAgent - 多AI Agent与文件音视频管理系统 实施计划

## Context
构建一个全栈系统：Go服务端 + Flutter全端客户端（Web/Android/iOS），支持多AI Agent通道异步通信、文件管理、音视频播放。服务端与客户端通过WebSocket长连接通信，使用OAuth2认证，SQLite+Redis存储。

---

## 1. 项目结构

```
4wagent/
├── server/                     # Go服务端
│   ├── cmd/server/main.go      # 入口
│   ├── internal/
│   │   ├── config/             # 配置加载 (YAML)
│   │   ├── auth/               # OAuth2 + JWT
│   │   ├── ws/                 # WebSocket连接管理 & 协议
│   │   ├── agent/              # Agent loop + LLM调用
│   │   ├── mcp/                # MCP客户端 (stdio/unix/http)
│   │   ├── file/               # 文件管理服务
│   │   ├── media/              # 媒体流 (Range请求)
│   │   ├── channel/            # 频道管理
│   │   ├── model/              # 数据模型
│   │   ├── store/              # SQLite数据层
│   │   └── permission/         # 权限控制
│   ├── migrations/             # SQLite迁移文件
│   ├── go.mod
│   └── config.yaml             # 配置模板
│
├── client/                     # Flutter客户端
│   ├── lib/
│   │   ├── main.dart
│   │   ├── app/                # 路由、主题、全局状态
│   │   ├── auth/               # OAuth2 Google登录
│   │   ├── ws/                 # WebSocket连接 & 协议codec
│   │   ├── channels/           # 频道列表 & 聊天界面
│   │   ├── editor/             # 文本编辑器 + Markdown预览
│   │   ├── media/              # 音视频播放器
│   │   ├── files/              # 文件浏览器
│   │   ├── sync/               # 照片同步上传
│   │   └── models/             # 数据模型
│   ├── pubspec.yaml
│   └── android/ ios/ web/      # 平台配置
│
└── proto/                      # WebSocket协议定义文档
    └── protocol.md
```

## 2. WebSocket通信协议

### 2.1 连接与认证
- 客户端通过 `wss://host/ws?token=<JWT>` 建立连接
- JWT由OAuth2登录后服务端签发，包含 user_id, roles, exp
- 心跳: 客户端每30s发ping，服务端超时60s断开

### 2.2 消息格式 (JSON)
```json
{
  "id": "uuid",
  "type": "chat|file|system|ack",
  "action": "send|browse|rename|move|delete|read|write|subscribe|unsubscribe",
  "channel_id": "string",
  "payload": {},
  "ts": 1234567890
}
```

### 2.3 核心消息类型
| type | action | 方向 | 说明 |
|------|--------|------|------|
| chat | send | C→S | 发送文本/图片/视频消息到agent通道 |
| chat | reply | S→C | Agent回复（支持streaming，分chunk推送） |
| chat | history | C→S | 拉取历史消息 |
| file | browse | C→S | 浏览目录，返回文件列表 |
| file | rename | C→S | 重命名文件 |
| file | move | C→S | 批量移动文件 |
| file | delete | C→S | 批量删除文件 |
| file | read | C→S | 异步读取文件（大文件分chunk） |
| file | write | C→S | 异步写入文件（大文件分chunk） |
| file | progress | S→C | 文件操作进度通知 |
| system | sync | S→C | 频道数据同步通知 |
| system | error | S→C | 错误通知 |

### 2.4 权限控制
- 每个用户有角色 (admin/user/viewer)
- 每个频道/目录有独立的访问权限
- 文件操作在服务端校验路径权限，防止目录穿越

## 3. 服务端技术选型 (Go)
- HTTP框架: `chi`
- WebSocket: `nhooyr.io/websocket`
- SQLite: `modernc.org/sqlite`
- Redis: `github.com/redis/go-redis/v9`
- JWT: `github.com/golang-jwt/jwt/v5`
- OAuth2: `golang.org/x/oauth2` (Google provider)
- 配置: `gopkg.in/yaml.v3`

## 4. Flutter客户端技术选型
- 状态管理: `riverpod`
- WebSocket: `web_socket_channel`
- OAuth2: `google_sign_in`
- Markdown: `flutter_markdown`
- 视频播放: `video_player` + `chewie`
- 音频播放: `just_audio`
- 后台任务: `workmanager`
- 路由: `go_router`

## 5. 数据库Schema (SQLite)
```sql
CREATE TABLE users (
    id TEXT PRIMARY KEY,
    email TEXT UNIQUE NOT NULL,
    name TEXT,
    avatar_url TEXT,
    role TEXT DEFAULT 'user',
    created_at INTEGER
);

CREATE TABLE channels (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    agent_config TEXT,
    owner_id TEXT REFERENCES users(id),
    created_at INTEGER
);

CREATE TABLE channel_members (
    channel_id TEXT REFERENCES channels(id),
    user_id TEXT REFERENCES users(id),
    role TEXT DEFAULT 'member',
    PRIMARY KEY (channel_id, user_id)
);

CREATE TABLE messages (
    id TEXT PRIMARY KEY,
    channel_id TEXT REFERENCES channels(id),
    sender TEXT NOT NULL,
    content_type TEXT NOT NULL,
    content TEXT NOT NULL,
    created_at INTEGER
);

CREATE TABLE file_permissions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id TEXT REFERENCES users(id),
    path_prefix TEXT NOT NULL,
    actions TEXT NOT NULL
);
```

## 6. 里程碑

| 阶段 | 内容 |
|------|------|
| **M1** | 项目初始化 + OAuth2认证 + WebSocket基础连接 |
| **M2** | 频道管理 + 聊天消息收发 + 多设备同步 |
| **M3** | Agent Loop + LLM集成 + MCP工具调用 |
| **M4** | 文件管理全流程（浏览/编辑/批量操作） |
| **M5** | 媒体播放 + 后台播放 + 照片同步 |
| **M6** | 权限系统完善 + 测试 + 部署配置 |
