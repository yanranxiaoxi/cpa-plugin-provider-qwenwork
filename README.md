[English](./README.md) | [简体中文](./README.zh-Hans.md)

# QwenWork Provider

[GitHub Releases](https://github.com/yanranxiaoxi/cpa-plugin-provider-qwenwork/releases) · [GitLab Releases](https://gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-qwenwork/-/releases)

A native [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) (CPA) v8 plugin that connects
[QwenWork](https://www.qwenwork.cn/) accounts, both the China edition (千问办公) and the global edition.
You authorise in the browser; CPA then manages the credential, models and quota.

This is an unofficial plugin, not affiliated with Alibaba or QwenWork.

## Features

| Feature | Details |
|---|---|
| **Two editions** | Separate sign-in entries, account types and gateways for China and global accounts |
| **Live model catalogue** | Read from the same catalogue as the official client. New models need no plugin update |
| **Quota** | Plan, total and available credits, plus daily, monthly and long-term wallet balances |
| **Protocol** | Chat Completions upstream with streaming and tool calls; CPA converts other protocols |

## Quick start

You need CPA v8 with plugin support and its management panel, CPAMC.

### 1. Install

Merge the following settings into your existing CPA configuration. The example uses GitLab Stable. For GitHub Releases or Nightly, replace the URL with the corresponding one below. Restart CPA, then install and enable `provider-qwenwork` in the CPAMC plugin store.

```yaml
plugins:
  enabled: true
  store-sources:
    - https://cpa.registry.soraharu.com/registry.json
```

<details>
<summary>Install manually</summary>

Use either release link above to download the ZIP for the **OS and architecture of the CPA process**. Verify its SHA-256 against `checksums.txt` (GitHub) or `SHA256SUMS` (GitLab) for the same release. Extract only the top-level library, keeping its filename. Example:
`plugins/linux/amd64/provider-qwenwork.so` (`.dylib` on macOS,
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
| GitLab Stable | Linux, macOS 12+, Windows; amd64 and arm64 | `https://cpa.registry.soraharu.com/registry.json` |
| GitHub Releases | Linux, macOS 12+, Windows; amd64 and arm64 | `https://cpa.registry.soraharu.com/github/registry.json` |
| Nightly | Linux amd64 | `https://cpa.registry.soraharu.com/nightly/registry.json` |

Use one channel at a time. Linux builds need glibc 2.17 or later, so Alpine and other musl systems are not supported.

### 2. Connect an account

In CPAMC, open **OAuth Login** and choose the edition where you signed up. Follow the browser link and approve your request within 5 minutes. Keep CPAMC open while the plugin polls; if the session expires, start again. A China account cannot sign in through the global entry, or vice versa.

| Entry | Edition | Account type | Credential file |
|---|---|---|---|
| QwenWork (CN) | China, `qwenwork.cn` | `qwenwork-cn` | `qwenwork-cn-*.json` |
| QwenWork (Global) | Global, `qwenwork.ai` | `qwenwork-global` | `qwenwork-global-*.json` |

Do not enable another plugin that registers either account type.

### 3. Check the result

In **Auth Files**, confirm the account was saved and inspect its model list. Refresh **Quota Management** for usage. To test inference, send a short message to a model listed for this account. Requests may consume credits.

Confirm that the account type matches the selected edition. If the list is empty, check access to the corresponding gateway (`gateway.qwenwork.cn` or `gateway.qwenwork.ai`).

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
| `vX.Y.Z` tag | GitLab Release for 6 platforms; a separate job mirrors the same ZIPs to GitHub Releases |

Both refresh the [plugin registry](https://gitlab.soraharu.com/XiaoXi/cpa-plugins-registry), which also documents how
long older packages are kept.

## Licence

[MIT](LICENSE). The provider's name and icon are used for identification only.

Adapted from [QWork OAuth v0.2.13 by 王小帅](https://github.com/wangxiaoshuai136/cpa-plugin-qwork-oauth/tree/eb6f117efe1f91ec3a03fadeec48b62e2e6d3872), whose copyright notice is kept in [LICENSE](LICENSE).
