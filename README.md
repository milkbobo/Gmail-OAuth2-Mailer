# Gmail OAuth2 Mailer

一个用 Go 编写的 Gmail OAuth2 授权 + 邮件发送命令行工具。

通过 Google OAuth2 授权码流程获取 `access_token` 与 `refresh_token`，本地持久化后即可调用 Gmail API 发送邮件。Token 过期时会用 `refresh_token` 自动刷新，无需重复登录。

---

## ✨ 功能特性

- **OAuth2 授权码流程**：本地启动 `:8080` 回调服务器，浏览器授权后自动接收授权码（`code`）。
- **手写 Token 交换**：不依赖 `oauth2.Config.Exchange`，用原生 `net/http` 直接调用 Google Token 端点（`https://oauth2.googleapis.com/token`），完整还原库内部实现（表单参数 + `AuthStyleInParams` + JSON 解析）。
- **Token 本地持久化**：首次授权后保存到 `token_data.json`，后续运行自动加载；过期时用 `refresh_token` 自动刷新。
- **全量代理支持**：所有出站 HTTP 请求走本地代理 `http://127.0.0.1:10808`，而本地回调监听器不受影响。
- **强制 IPv4**：避免本机 IPv6 环境下拨号异常。
- **Gmail 发件**：基于 Gmail API 发送 Raw 格式邮件。
- **登录态展示**：通过 OAuth2 API 获取当前登录用户邮箱。

---

## 🧱 技术栈

| 组件 | 说明 |
|------|------|
| Go | 1.25+ |
| `golang.org/x/oauth2` | OAuth2 流程封装、Token 自动刷新 |
| `google.golang.org/api/gmail/v1` | Gmail 发件 |
| `google.golang.org/api/oauth2/v2` | 获取登录用户信息 |

---

## 🚀 快速开始

### 1. 准备 Google Cloud 凭据

1. 前往 [Google Cloud Console](https://console.cloud.google.com/) 创建项目。
2. 启用 **Gmail API**。
3. 创建 **OAuth 客户端 ID**（类型选「桌面应用」），下载 `credentials.json`。
4. 把 `credentials.json` 放到项目根目录。

### 2. 安装依赖并运行

```bash
go mod tidy
go run main.go
```

### 3. 首次授权流程

1. 终端会打印一个授权 URL，在浏览器中打开并登录 Google 账号。
2. 授权成功后，Google 会回调到本地 `http://localhost:8080/?code=...`。
3. 程序自动用授权码换取 Token，并保存到 `token_data.json`。
4. 之后再次运行会直接加载本地 Token，无需重复授权。

---

## 🔧 配置说明

| 文件 / 参数 | 作用 | 默认值 |
|-------------|------|--------|
| `credentials.json` | Google Cloud 下载的 OAuth 凭据 | 项目根目录 |
| `token_data.json` | 运行时生成，保存 Token | 项目根目录 |
| `:8080` | 本地回调监听端口 | `main.go` 中 `getTokenFromWeb` |
| `http://127.0.0.1:10808` | 出站 HTTP 代理 | `main.go` 中 `init()` |

> 修改代理或端口请编辑 `main.go` 顶部的常量与 `init()` 函数。

---

## 📁 项目结构

```
.
├── main.go              # 全部实现：授权、Token 交换、发件、代理
├── credentials.json     # 你从 Google Cloud 下载的凭据（需自备）
├── token_data.json      # 运行后生成的 Token 缓存（自动）
├── go.mod
└── README.md
```

---

## 🔍 核心实现解读

### 手写 Token 交换（`exchangeTokenByHTTP`）

等价于 `config.Exchange(ctx, code)`，但用原生 `net/http` 直接打 Google Token 端点：

- 构造 `application/x-www-form-urlencoded` 表单（`grant_type=authorization_code`、`code`、`redirect_uri`）
- Google 要求 `client_id` / `client_secret` 放**表单参数**（`AuthStyleInParams`），而非 Header
- POST 到 `config.Endpoint.TokenURL`，解析 JSON 取出 `access_token` / `refresh_token` / `expires_in`
- 响应体读取限制 1MB，非 2xx 返回原始错误体

### 全量代理

`init()` 中替换 `http.DefaultTransport`：

- `exchangeTokenByHTTP` 用的 `http.DefaultClient` → 走代理
- `config.Client` 内部刷新 token、Gmail/Userinfo API 调用 → 走代理
- 本地 `:8080` 回调监听器是入站监听，不经过 transport，**不受影响**

---

## 📝 权限范围（Scopes）

```
gmail.GmailSendScope            // 发送邮件
oauth2v2.UserinfoEmailScope     // 读取登录用户邮箱
```

---

## ⚠️ 注意事项

- `credentials.json` 和 `token_data.json` 含敏感信息，**请勿提交到公开仓库**（建议加入 `.gitignore`）。
- 代理地址 `127.0.0.1:10808` 需与你的本地代理客户端一致（如 v2ray/clash 的 HTTP 入站端口）。
- 若代理为 SOCKS5，需改用 `golang.org/x/net/proxy` 包。
- Google OAuth 客户端类型建议选「桌面应用」，并确保授权回调地址与 `config.RedirectURL` 一致。

---

## 📜 License

MIT
