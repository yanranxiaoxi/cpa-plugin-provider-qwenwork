[English](./README.md) | [简体中文](./README.zh-Hans.md)

# QwenWork Provider

[GitHub Releases](https://github.com/yanranxiaoxi/cpa-plugin-provider-qwenwork/releases) · [GitLab Releases](https://gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork/-/releases)

[CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI)（CPA）v8 原生插件，用于接入
[千问办公 / QwenWork](https://www.qwenwork.cn/) 账号，支持中国版与国际版。
在浏览器中完成授权后，凭据、模型和额度都由 CPA 管理。

本项目为非官方插件，与阿里巴巴或千问办公无隶属关系。

## 特性

| 功能 | 说明 |
|---|---|
| **双版本** | 中国版与国际版各有独立的登录入口、账号类型和网关 |
| **动态模型目录** | 读取官方客户端使用的同一份目录，官方增删模型后无需更新插件 |
| **额度** | 显示套餐、总额度、可用额度，以及每日、月度和长期钱包余额 |
| **协议** | 上游使用 Chat Completions，支持流式输出与工具调用，其他协议由 CPA 转换 |

## 快速开始

需要支持插件的 CPA v8 及其管理面板 CPAMC。

### 1. 安装

将以下设置合并到 CPA 的现有配置中。示例使用 GitLab 正式源；如需 GitHub Releases 或 Nightly，请用下表中的对应地址替换示例地址。重启 CPA，在 CPAMC 插件商店安装并启用 `provider-qwenwork`。

```yaml
plugins:
  enabled: true
  store-sources:
    - https://cpa.registry.soraharu.com/registry.json
```

<details>
<summary>手动安装</summary>

从上方任一发布页下载适用于 CPA 所在系统和处理器架构的 ZIP。对照同一版本的 `checksums.txt`（GitHub）或 `SHA256SUMS`（GitLab）校验 ZIP 的 SHA-256。只解压根目录下的动态库，保留原文件名，例如
`plugins/linux/amd64/provider-qwenwork.so`（macOS 为 `.dylib`，Windows 为 `.dll`）。合并以下配置并重启 CPA：

```yaml
plugins:
  enabled: true
  configs:
    provider-qwenwork:
      enabled: true
```

</details>

| 通道 | 平台 | 插件源 |
|---|---|---|
| GitLab Stable | Linux、macOS 12+、Windows，amd64 与 arm64 | `https://cpa.registry.soraharu.com/registry.json` |
| GitHub Releases | Linux、macOS 12+、Windows，amd64 与 arm64 | `https://cpa.registry.soraharu.com/github/registry.json` |
| Nightly | Linux amd64 | `https://cpa.registry.soraharu.com/nightly/registry.json` |

同一插件只选一个源。Linux 包需要 glibc 2.17 及以上，不支持 Alpine 等 musl 系统。

### 2. 接入账号

在 CPAMC 中打开 **OAuth 登录**，按注册账号时使用的站点选择入口。打开浏览器链接，在 5 分钟内确认本人发起的请求。请保持管理页打开，等待插件轮询完成；若会话过期，请重新发起登录。两个站点的账号互不通用。

| 入口 | 版本 | 账号类型 | 认证文件 |
|---|---|---|---|
| QwenWork (CN) | 中国版 `qwenwork.cn` | `qwenwork-cn` | `qwenwork-cn-*.json` |
| QwenWork (Global) | 国际版 `qwenwork.ai` | `qwenwork-global` | `qwenwork-global-*.json` |

不要同时启用其他占用这两个账号类型的插件。

### 3. 确认结果

在 **认证文件** 中确认账号已保存并查看模型列表，再到 **额度管理** 刷新用量。首次测试请选择该账号实际列出的模型，发送一条简短消息；请求可能消耗额度。

核对账号类型是否匹配所选站点。若模型列表为空，检查 CPA 所在机器能否访问对应的网关（`gateway.qwenwork.cn` 或 `gateway.qwenwork.ai`）。

中国版和国际版均支持 CPA 自动续期和「续期全部凭证」。升级后重启 CPA，使旧凭据重新加载。插件按设备令牌与刷新令牌中较早的到期时间安排续期，最多提前 10 分钟；缺少或已过期的刷新令牌需要重新授权。

## 模型

- 目录来自 `/api/desktop/chat-modes`，只注册已启用且可输出文本的模型，ID 与上游一致。
- CPA 加载或刷新凭据时重新获取；获取失败时保留上一次的列表。
- 目录明确给出输入模态、支持参数和输出上限时优先采用，否则沿用 `is_vl` 等字段。支持图片输入不代表能生成图片。
- 模型说明会追加价格倍率、有效活动和上下文档位。倍率不是单价，档位也不改变模型名或 `max_input_tokens`。
- 仅在 `is_reasoning` 为真且策略包含有效 `effort` 时声明思考档位。另外保留中国版实测可用的档位：`deepseek-flash` 的 medium，`qwen3.8-flash` 的 high 与关闭思考。

## 额度

- 两个版本使用同一套接口和展示规则，时间按北京时间显示。
- 企业版的可用总额受企业积分池限制，可能明显低于「总额度 − 已用」，此时会另外显示「个人剩余」标签。
- 下次刷新、套餐到期和钱包到期是各自独立的标签。到期不等于重置，插件也不会推算重置时间。

## 网络

请求使用 Go 的标准代理环境变量，不读取 CPA 的单凭据代理设置。

## 安全

- 认证文件等同于账号访问权限。请限制认证文件和管理面板的访问，切勿提交、分享或写入日志。
- 不要分享登录链接。CPA 可从公网访问时，请使用 HTTPS。
- 上游接口与条款可能变化，请确认你的使用方式符合平台规定。

## 开发

需要 Go 1.24+、CGO 和 C 编译器。以 Linux 为例：

```sh
go test -mod=readonly ./...
mkdir -p dist
CGO_ENABLED=1 go build -mod=readonly -trimpath -buildmode=c-shared \
  -ldflags '-s -w -X gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork/internal/cpa.Version=0.1.0-dev' \
  -o dist/provider-qwenwork.so ./cmd/qwenwork-plugin
```

| 触发 | 发布内容 |
|---|---|
| 推送 `main` | Linux amd64 Nightly，只保留最新一个 |
| `vX.Y.Z` 标签 | GitLab 发布 6 个平台的正式包，独立作业将相同 ZIP 同步到 GitHub Releases |

两者都会刷新[插件注册表](https://gitlab.soraharu.com/XiaoXi/cpa-plugins-registry)，旧包的保留规则也见该仓库。

## 许可证

[MIT](LICENSE)。服务商名称与图标仅用于标识。

基于[王小帅的 QWork OAuth v0.2.13](https://github.com/wangxiaoshuai136/cpa-plugin-qwork-oauth/tree/eb6f117efe1f91ec3a03fadeec48b62e2e6d3872) 精简适配，其版权声明保留在 [LICENSE](LICENSE) 中。
