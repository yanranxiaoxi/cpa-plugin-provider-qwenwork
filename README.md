[English](#) | [简体中文](./README.zh-Hans.md)

# QwenWork Provider

A native [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) (CPA) v8 plugin that connects
[QwenWork](https://www.qwenwork.cn/) accounts, both the China edition (千问办公) and the global edition.
You authorise in the browser; CPA then manages the credential, models and quota.

This is an unofficial plugin, not affiliated with Alibaba or QwenWork.

## Features

| | |
|---|---|
| **Two editions** | Separate sign-in entries, account types and gateways for China and global accounts |
| **Live model catalogue** | Read from the same catalogue as the official client. New models need no plugin update |
| **Quota** | Plan, total and available credits, plus daily, monthly and long-term wallet balances |
| **Protocol** | Chat Completions upstream with streaming and tool calls; CPA converts other protocols |

## Quick start

You need CPA v8 with plugin support and its management panel, CPAMC.

### 1. Install

Add the plugin registry to your CPA config, then install and enable `provider-qwenwork` from the plugin store:

```yaml
plugins:
  enabled: true
  store-sources:
    - https://cpa.registry.soraharu.com/registry.json
```

<details>
<summary>Install manually</summary>

Download the package for your platform from [Releases](https://gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork/-/releases) and put the library in the
matching plugin directory, for example `plugins/linux/amd64/provider-qwenwork.so` (`.dylib` on macOS,
`.dll` on Windows). Merge this into your config and restart CPA:

```yaml
plugins:
  enabled: true
  configs:
    provider-qwenwork:
      enabled: true
```

</details>

| Channel | Platforms | Registry |
|---|---|---|
| Stable | Linux, macOS 12+, Windows; amd64 and arm64 | `https://cpa.registry.soraharu.com/registry.json` |
| Nightly | Linux amd64 | `https://cpa.registry.soraharu.com/nightly/registry.json` |

Use one channel at a time. Linux builds need glibc 2.17 or later, so Alpine and other musl systems are not supported.

### 2. Connect an account

In CPAMC open **OAuth Login**, pick the entry that matches your account, open the link and confirm
within 5 minutes. Accounts are not interchangeable between editions.

| Entry | Edition | Account type | Credential file |
|---|---|---|---|
| QwenWork (CN) | China, `qwenwork.cn` | `qwenwork-cn` | `qwenwork-cn-*.json` |
| QwenWork (Global) | Global, `qwenwork.ai` | `qwenwork-global` | `qwenwork-global-*.json` |

Do not enable another plugin that registers either account type.

### 3. Check the result

The account appears under **Auth Files**, where you can view its models and set aliases or exclusions.
Refresh **Quota Management** to see the balance.

Both editions support automatic and bulk credential refresh. Restart CPA after upgrading to reload existing credentials. Renewal is scheduled up to ten minutes before the earlier device or refresh token expiry. Sign in again if the refresh token is missing or expired.

## Models

- The catalogue comes from `/api/desktop/chat-modes`. Only enabled models that can output text are registered, under their upstream IDs.
- CPA fetches it again when it loads or refreshes a credential. If that fails, the previous list is kept.
- Explicit input modalities, supported parameters and output limits are used when present; otherwise fields such as `is_vl` apply. Image input does not imply image generation.
- Descriptions add the price multiplier, active promotions and context tiers. A multiplier is not a unit price, and tiers do not change the model name or `max_input_tokens`.
- Reasoning levels are declared only when `is_reasoning` is true and the strategy has a valid `effort`. Levels verified on the China edition are also kept: medium for `deepseek-flash`, high and off for `qwen3.8-flash`.

## Quota

- Both editions use the same API and display rules. Times are shown in Beijing time.
- On enterprise plans the available total is capped by the company pool and can be well below "total − used". A separate label then shows the personal remainder.
- Next refresh, plan expiry and wallet expiry are separate labels. An expiry is not a reset, and the plugin does not infer one.

## Networking

Requests use Go's standard proxy environment variables. The per-credential proxy setting in CPA is not applied.

## Security

- Credential files grant access to your account. Restrict who can read them and the management panel, and never commit, share or log them.
- Do not share sign-in links. Use HTTPS when CPA is reachable from a public network.
- Upstream APIs and terms may change. Make sure your use is permitted.

## Development

Requires Go 1.24+, CGO and a C compiler. On Linux:

```sh
go test -mod=readonly ./...
mkdir -p dist
CGO_ENABLED=1 go build -mod=readonly -trimpath -buildmode=c-shared \
  -ldflags '-s -w -X gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork/internal/cpa.Version=0.1.0-dev' \
  -o dist/provider-qwenwork.so ./cmd/qwenwork-plugin
```

| Trigger | Published |
|---|---|
| Push to `main` | Nightly for Linux amd64; only the latest is kept |
| `vX.Y.Z` tag | Stable packages for 6 platforms and a GitLab Release |

Both refresh the [plugin registry](https://gitlab.soraharu.com/XiaoXi/cpa-plugins-registry), which also documents how
long older packages are kept.

## Licence

[MIT](LICENSE). The provider's name and icon are used for identification only.

Adapted from [QWork OAuth v0.2.13 by 王小帅](https://github.com/wangxiaoshuai136/cpa-plugin-qwork-oauth/tree/eb6f117efe1f91ec3a03fadeec48b62e2e6d3872), whose copyright notice is kept in [LICENSE](LICENSE).
