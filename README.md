# QwenWork Provider · CPA 原生插件

通过 CPAMC 的「OAuth 登录」接入 QwenWork (CN)（千问办公）和 QwenWork (Global)（国际版），认证文件、模型规则和额度都交给 CPA 管理。只支持用户主动在浏览器授权，不读取本机客户端数据，不需要额外后台或中转服务。

## 使用

1. 使用支持插件的 CPA v8 和配套 CPAMC。将与宿主系统及架构匹配的动态库安装到 CPA 插件目录，例如 `plugins/linux/amd64/provider-qwenwork.so`（macOS 为 `.dylib`，Windows 为 `.dll`），在「插件」中启用 `provider-qwenwork`。不要同时启用其他占用提供商 ID `qwenwork-cn` 或 `qwenwork-global` 的插件。
2. 在「OAuth 登录」按账号所属版本选择入口，打开链接，选择账号并确认，5 分钟内完成。返回管理页面等待结果，超时重新发起。不要分享授权链接或认证文件。

   | 入口 | 版本 | 提供商 ID | 认证文件 |
   | --- | --- | --- | --- |
   | QwenWork (CN) | 中国版 `qwenwork.cn` | `qwenwork-cn` | `qwenwork-cn-*.json` |
   | QwenWork (Global) | 国际版 `qwenwork.ai` | `qwenwork-global` | `qwenwork-global-*.json` |

   两个版本账号互不通用，网关、OAuth 客户端和回调均取自官方桌面客户端。之后的续期、推理和额度查询都自动使用认证文件所属版本。
3. 在「认证文件」查看相应账号的模型，模型 ID 与千问办公上游一致（例如 `flash`、`qwen4-max`）。与其他渠道同名的模型由 CPA 按路由规则选择。模型列表实时读取官方客户端使用的模型目录（`/api/desktop/chat-modes`），只收录已启用的模型，名称、上下文长度和图片输入能力均取自目录，官方增删模型后无需更新插件。CPA 在加载或刷新凭据时重新获取；获取失败时保留上一次的模型列表。CPA 负责排除、别名及路由，刷新凭据保留已有规则。上游使用 Chat Completions，支持流式输出与工具调用，其他协议由 CPA 转换。
4. 在「额度管理」按账号刷新。国际版与中国版使用同一套接口和展示规则。显示平台返回的套餐、总额度、可用总额和每日、月度、长期钱包余额。企业版的可用总额受企业积分池限制，可能明显低于「总额度 − 已用」（网页版显示的个人预估值）；此时额外显示「个人剩余」标签，进度条按实际可用计算。下次刷新、套餐到期（以及缺少刷新日时唯一匹配的月度积分钱包有效期）各自显示为独立标签，数值为剩余天数，时间按北京时间显示。套餐到期和钱包到期均不等于重置。仅在总量与剩余量均有效时展示套餐进度，不推算月初重置，不把月度积分映射成周窗口。当前 CPAMC 插件时间轴不支持月度周期。

插件非官方，依赖平台接口及授权政策；请仅在允许的范围内使用自己的账号。账号失效且无法刷新时，请重新授权。插件 HTTP 请求使用 Go 默认环境代理，不读取 CPA 单凭据代理设置。

若目录提供显式输入模态、支持参数和输出上限，则优先采用；未提供时沿用 `is_vl` 等原有信息。只注册可输出文本的对话能力，图片输入不代表图片生成。

模型说明保留原文，并按目录追加价格倍率、有效活动的标签与时间窗（含上游时区）、上下文档位及默认标记。倍率不是绝对单价，活动状态以最近一次目录刷新为准。档位仅供参考，不改变模型名或 `max_input_tokens` 上限。

仅在 `is_reasoning` 为真且策略包含有效 `effort` 时声明思考档位。桌面档位不是完整的 API 枚举，另保留中国区实测可用的 `deepseek-flash` 的 medium 和 `qwen3.8-flash` 的 high、关闭思考。模型说明优先展示默认策略对应的强度，缺失时参考 `thinking_config` 和 `model_params`，不改写请求。

## 本地构建

正式版提供 Linux、macOS（12 及以上）和 Windows 的 amd64 与 arm64 安装包，Nightly 只提供 Linux amd64。Linux 包需要 glibc 2.17 及以上，不支持 Alpine 等 musl 系统。

需要 Go 1.24+、CGO 和目标平台的 C 编译器。以 Linux 为例：

```sh
go test ./...
CGO_ENABLED=1 go build -trimpath -buildmode=c-shared \
  -ldflags '-s -w -X gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork/internal/cpa.Version=0.1.0' \
  -o provider-qwenwork.so ./cmd/qwenwork-plugin
```

测试使用本地模拟 HTTP 服务，不访问真实账号。发布前还应在目标 CPA 上检查登录、重启后的凭据加载、别名和排除请求路由、实际推理及与平台对账。

基于 [王小帅的 QWork OAuth v0.2.13](https://github.com/wangxiaoshuai136/cpa-plugin-qwork-oauth/tree/eb6f117efe1f91ec3a03fadeec48b62e2e6d3872) 精简适配，保留 [MIT 许可](LICENSE)。
