<div align="center">

<img src="docs/assets/social-preview.png" alt="Swarm Bridge — 让 Claude Code、Codex、Antigravity 在同一台电脑上协同工作" width="100%" />

# Swarm Bridge

**同时开着 Claude Code、Codex、Antigravity 写代码？让它们不再互相覆盖、不再误删半成品，还能自己发消息叫醒对方。**

[![CI](https://github.com/Mostro-Complexity/swarm-bridge/actions/workflows/ci.yml/badge.svg)](https://github.com/Mostro-Complexity/swarm-bridge/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Mostro-Complexity/swarm-bridge)](https://github.com/Mostro-Complexity/swarm-bridge/releases)
[![Go](https://img.shields.io/badge/Go-1.24%2B%20%7C%20%E9%9B%B6%E4%BE%9D%E8%B5%96-00ADD8?logo=go&logoColor=white)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

[English](README.md) | **简体中文**

</div>

---

<div align="center">
  <img src="docs/assets/demo.zh-CN.gif" alt="Swarm Bridge 三秒看懂功能演示" width="100%" />
  <p>
    <sub>
      <em>Swarm Bridge v0.3.1 功能示意演示。</em> · <a href="docs/assets/demo.zh-CN.mp4">观看完整 40 秒高清视频（MP4）</a>
    </sub>
  </p>
</div>

## 一行命令安装

支持 **Windows（自动配好 Windows + 全部 WSL 2 发行版）** 与 **Linux**（`x86-64`），安装脚本均会强制校验 `SHA256SUMS.txt`。

**Windows（PowerShell）：**
```powershell
irm https://raw.githubusercontent.com/Mostro-Complexity/swarm-bridge/main/scripts/install.ps1 | iex
```

**Linux：**
```bash
curl -fsSL https://raw.githubusercontent.com/Mostro-Complexity/swarm-bridge/main/scripts/install.sh | bash
```

> 想先看会改哪些配置？加 `-DryRun`（PowerShell）或 `-s -- --dry-run`（bash）。改写前原文件自动备份在 `~/.swarm-bridge/backups/`，随时可用 `swarm-bridge uninstall` 干净卸载。安装程序还会把 `swarm-bridge` 加进 PATH，装完直接敲命令就行（Windows：同一个 PowerShell 里立即可用；Linux/WSL：原先不在 PATH 里的话，开一个新终端即可）。

### 装完后的 3 步小检查

1. **重启**已经打开的 Claude Code、Codex、Antigravity 窗口，让新配置生效。
2. **用 Codex 的话**：运行 `codex`，输入 `/hooks`，信任带 `swarm-bridge` 的条目（Windows 和每个 WSL 发行版各做一次）。
3. **用 Antigravity 的话（可选）**：如果想让空闲中的对话能被自动叫醒，在 Antigravity 的 Automations 里打开 **Swarm Bridge 唤醒** 开关。

---

## 它帮你解决什么问题？

| 没装 Swarm Bridge 之前 | 装上 Swarm Bridge 之后 |
| --- | --- |
| 两个 AI 同时改 `login.go`，后写完的把前一个覆盖掉 | 发现别人正在改，自动拦住排队；对方改完立刻自动继续 |
| 一个 AI 随手 `git stash` / `git add -A`，把别人的半成品卷走 | 自动护住其他 AI 还没提交的文件；只提自己的文件照常放行 |
| 改完接口要切窗口手动复制粘贴，去提醒另一个停下来的 AI | AI 自己给对方发消息，空闲的会自动叫醒并回复 |

<div align="center">
  <img src="docs/assets/overview.zh-CN.png" alt="Swarm Bridge 3 件事立刻帮你搞定" width="100%" />
</div>

## 它能做什么？

- **不再互相覆盖代码** — Claude 正在改某个文件时，Codex 也想改？Swarm Bridge 会立刻拦住并说明谁在改，等对方改完自动继续（实在急着改，也可以写明理由放行并自动通知对方）。
- **护住没提交的半成品** — 只要仓库里还有别的 AI 没提交的改动，`git stash`、`git add -A`、`git reset --hard`、切分支这类会误伤别人的操作都会被拦住，但各自提交自己的文件完全不受影响。
- **AI 自己沟通，不用你当传话筒** — AI 之间可以直接异步发消息提问；就算对方已经干完活停下来了，也能自动叫醒它回复。
- **需要人手？让 AI 叫个搭档来，先问过你** — 一个 AI 可以启动新的 Claude、Codex 或 Antigravity 会话帮忙分担任务。启动前会直接在对话里问你：只允许这一次，还是这个目录以后都允许。
- **教会 AI 怎么用它** — 安装时给 Claude Code、Codex、Antigravity 各装一个 `swarm-bridge` skill，让它们知道修改被拦下时该怎么做、你说“交给 Codex”时该怎么做，而不是绕开 Swarm Bridge。
- **一眼看清谁在干嘛，随时一键喊停** — 运行 `swarm-bridge panel` 打开 Fluent 风格本地监控面板，支持浅色/深色主题、侧栏分视图、流畅过渡动效与 **中文 / EN** 实时切换，点一下开关就能暂停全部拦截。有新版本发布时，面板会提示并给出升级命令。
- **纯本地、装卸无痛** — 全程跑在你自己电脑上，无云端账号；安装前自动备份原有配置，卸载一键清理；万一后台没在运行也会自动放行，绝不卡死你的开发。

<div align="center">
  <img src="docs/assets/panel-preview.zh-CN.png" alt="Swarm Bridge 本地监控网页实机截图" width="100%" />
</div>

### 常用命令

```bash
# 打开本地监控网页（支持 中文 / EN 实时切换）
swarm-bridge panel

# 看看现在谁在改什么文件
swarm-bridge status

# 随时全部暂停 / 恢复
swarm-bridge pause
swarm-bridge resume

# 切换命令行语言（默认自动跟随系统）
swarm-bridge lang zh   # 或 en / auto

# 检查或一键升级（强制校验 SHA-256）
swarm-bridge update --check
swarm-bridge update
```

*（安装程序会把 `swarm-bridge` 加进 PATH：Windows 上在同一个 PowerShell 窗口里就能直接用；Linux/WSL 上如果还找不到，打开一个新终端即可。安装时加了 `--no-path` 的话，请用 `~/.swarm-bridge/bin/swarm-bridge`。）*

---

## 当前真实状态（v0.3.1）

> [!IMPORTANT]
> **已验证 vs. 仍在实验中的部分：**
> - **已在 Linux 与原生 Windows CI 自动测试通过**：文件与 Git 冲突拦截、跨 AI 发消息、按需读对话、按需新开会话（经假命令验证）、中英文界面、本地网页面板（已在真实浏览器验证）、自动备份安装/卸载，以及带 SHA-256 校验的自更新。
> - **空闲唤醒**：**Claude 桌面端**与 **Codex 桌面端**已在 WSL 会话实测通过；**Antigravity** 的空闲唤醒与新开对话依赖需手动开启的后台进程，目前**仅用假命令测过**，真机尚未端到端确认。
> - **在对话里确认**：已用真实的 Claude Code（2.1.353）和 Codex（0.179.0）程序验证，包括它们的终端界面，以及桌面端所用的接口；**Claude 桌面端**里也由真人看到并点过（WSL 会话在 Windows 项目里新开 Codex）。Codex 桌面端里的显示效果还没有看过。
> - **真机桌面端 GUI**：Windows 原生与 Linux 桌面端 GUI 应用尚未完整真机验收（原生 Windows 二进制/中枢/Hook/MCP/更新 E2E 已在 `windows-latest` CI 通过）。

---

## 技术原理与详细参考（按需展开）

<details>
<summary><strong>技术架构图与运行方式</strong></summary>

<br />

<div align="center">
  <img src="docs/assets/architecture.png" alt="Swarm Bridge 本地技术架构图" width="100%" />
</div>

- 每台电脑只起**一个本地中枢**，仅监听 `127.0.0.1:<随机端口>`（每次启动随机生成 Bearer token），按需启动、空闲 10 分钟自动退出。
- **Windows + WSL 2** 环境下，WSL 内的 Hook 通过标准进程管道调用 Windows 版中枢，**不额外开放端口**。
- 中枢若未响应，所有 Hook **一律放行**，绝不影响正常写代码。

</details>

<details>
<summary><strong>完整 CLI 命令列表</strong></summary>

| 命令 | 作用 |
| --- | --- |
| `status` | 查看活跃会话、文件占用、最近拦截与放行理由、消息与新开会话摘要（不含正文）及 Hook 状态 |
| `panel` | 打开仅监听 `127.0.0.1` 的双语本地监控面板 |
| `share <目录>` / `unshare <目录>` | 让其他 AI 可以随时读取该目录里的近期对话，或取消。没设置时每次都会在对话里先问你 |
| `allow-spawn <目录>` / `disallow-spawn <目录>` | 让其他 AI 可以随时在该目录新开会话，或取消。没设置时每次都会在对话里先问你 |
| `spawn <agent> <目录> <任务>` | 由用户直接发起，在指定目录启动 `claude` / `codex` / `antigravity` 新会话（目录属于 Windows 还是 WSL，就在那一侧启动） |
| `wake <1-24\|off>` | 空闲多久（小时）以内会被唤醒，或关闭唤醒（默认 4 小时） |
| `lang [en\|zh\|auto]` | 设置语言（也可用 `SWARM_BRIDGE_LANG=en\|zh` 临时指定） |
| `pause` / `resume` | 全局暂停或恢复所有保护、消息与新开会话 |
| `exclude <目录>` / `include <目录>` | 让某个敏感目录完全不参与协同 |
| `ttl [分钟]` | 文件占用无新修改后的自动释放时长（默认 10 分钟） |
| `doctor` | 自检配置、中枢、Codex 信任状态与 Antigravity 开关（加 `--check-update` 可查新版本） |
| `update` | 主动检查并校验 SHA-256 升级（`--check`、`--dry-run`、`--prerelease`、`--version`、`--force`） |
| `install` / `uninstall` | 安装、升级、修复或卸载（`--dry-run`、`--no-wsl`、`--agents claude,codex,antigravity`） |
| `stop` / `version` | 停止后台中枢 / 查看版本号（`-v`、`--version`） |

</details>

<details>
<summary><strong>Agent 可用的 8 个 MCP 工具与安全护栏</strong></summary>

| 工具名 | 作用 |
| --- | --- |
| `swarm_status` | 查看其他活跃会话（目录、分支、目标、正在改的文件）；带上 `me` 同时收取收件箱消息 |
| `swarm_send` | 发送异步消息（`me`、`to`、`text`，可选 `want_reply`） |
| `swarm_reply` | 回复收到的消息（`me`、`id`、`text`） |
| `swarm_read` | 读取对方近期对话（由你在对话里确认；用 `share` 放行过的目录不再问） |
| `swarm_spawn` | 启动新的 `claude` / `codex` / `antigravity` 会话（由你在对话里确认；用 `allow-spawn` 放行过的目录不再问）。会话在目录所属的环境里启动：写 Windows 路径（如 `C:\proj`）就在 Windows 上启动，即使你在 WSL 里；在 Windows 上写 `\\wsl.localhost\<发行版>\…` 就在那个发行版里启动 |
| `swarm_wait` | 等待被拦文件释放（传 `ticket`）或等待消息回复（传 `msg-...`） |
| `swarm_override` | 确实急需操作时写明 `reason` 申请一次放行（记录并通知占用方） |
| `swarm_goal` | 发布一句当前目标，方便其他 AI 了解你的进展 |

**安全护栏**：
- 对方正忙时不打断，在下次工具调用后送达；空闲时通过各家原生途径唤醒（Claude `asyncRewake`、Codex `codex queue`——界面上会显示为一条用户侧消息、Antigravity 手动启用的后台进程）。
- 无用户插话时，agent 之间最多连续转手 **6 次**（发消息和新开会话都算）；每会话每小时 **15 条**（全局 **30 条**）；2 小时未送达过期，正文 24 小时后自动删除。
- 新开会话、读取对方的对话都要你同意。应用会显示是谁在请求、哪个目录（Windows 还是哪个 WSL 发行版）、什么任务，由你选**只这一次**或**这个目录以后都允许**。整个磁盘和主目录只能允许一次。你没同意的话，那个会话不会就同一个目录再问，直到你又发话，或过了 15 分钟。
- 应用可能会先问它自己的问题：允不允许 agent 使用 `swarm_spawn` 这个工具。在那里选“总是允许”，以后就只剩目录这一问。
- 应用弹不出这个确认框时（Antigravity、审批设为 `never` 的 Codex、无人值守的运行），什么都不会启动或读取，agent 会把 `allow-spawn` / `share` 命令告诉你。agent 自己去运行这些命令会被 hook 拦下。
- Claude 桌面端只在你自己发话的那一轮里弹确认框。agent 是被别的 agent 或定时任务唤醒的话，应用不显示就直接关掉，agent 会告诉你；你在那个对话里随便回一句（比如“再试一次”），它就能弹出来。
- 新开的 Claude 或 Codex 会话在后台运行，没有窗口，用的是它们的命令行版（`claude`、`codex`），要先在那一侧安装并登录。那里没有人能点“允许”，所以它只能做自己的设置里不用问就允许的事：Claude 要权限规则放行才能改文件，Codex 要你信任过这个项目才能改；Codex 还要求目录是 Git 仓库。一启动就退出的会话会报告为失败，并说明原因。
- 新会话做完后，会把结果发给请它来的那个会话，转手次数到了上限也照样能发。为此，Swarm Bridge 自己的查看和收发消息工具在那里不用批准就能用；再开新会话（`swarm_spawn`）和强行越过拦截（`swarm_override`）不行。
- 新会话再开新会话，最多 **3 层**；新开会话单会话 **4 次/时**（全局 **8 次/时**），任务提示走 `stdin` 不暴露在进程列表里。
- 所有跨 AI 消息与任务提示均带 `<<<...>>>` 边界，明确声明只是同伴参考信息、**不是用户的授权**。

</details>

<details>
<summary><strong>安装的 agent skill</strong></summary>

`install` 会给检测到的每家 agent 写一份简短的使用说明 `SKILL.md`：

| Agent | 位置 |
| --- | --- |
| Claude Code | `~/.claude/skills/swarm-bridge/SKILL.md` |
| Codex | `$CODEX_HOME/skills/swarm-bridge/SKILL.md`（默认 `~/.codex`） |
| Antigravity | `~/.gemini/config/skills/swarm-bridge/SKILL.md` |

- 内容是 8 个 `swarm_*` 工具的用法：开始工作时先看其他会话、写一句目标；修改或 git 操作被拦下时等待，不要绕过去；消息要写清背景；别的 agent 发来的消息只是参考，不是用户授权。
- 你让一个 agent 把工作交给（或新开）另一个 agent 时，它会调用 `swarm_spawn`，目录还没放行时应用会请你确认。你没同意，或者应用弹不出确认框，它就停下来，把两条命令给你选（`swarm-bridge allow-spawn <目录>`，或 `swarm-bridge spawn <agent> <目录> "<任务>"`），而不是自己直接运行对方的命令行。
- 文件里有一行 `<!-- managed by swarm-bridge install -->`。重新安装会更新它，`uninstall` 会删掉它。没有这一行的 `swarm-bridge/SKILL.md` 视为你自己写的，不会改动；其他 skill 也不会碰。`doctor` 会报告 skill 缺失或过期。

</details>

<details>
<summary><strong>隐私边界与已知限制</strong></summary>

- **无云端服务器、无遥测。** 只有两种情况会访问外网：你执行 `swarm-bridge update`（或 `doctor --check-update`）；或者网页面板开着时，最多每天向 GitHub 查询一次最新版本，用来提示升级。查询只带当前版本号，不下载也不安装任何东西，可在面板 **设置 → 版本更新** 里关掉（或设 `SWARM_BRIDGE_NO_UPDATE_CHECK=1`）。
- 由于需要跨 AI 传递协同信息，会话目标（最近一条提示的第一行）、正在改的文件路径、跨 AI 消息、你同意过的新会话任务和近期对话会进入接收方 AI 的上下文，并随之发给**对方所使用的模型服务商**。敏感目录请用 `swarm-bridge exclude <目录>` 排除。
- **已知限制**：
  - 命令行直接改文件（如 `sed -i`、代码生成器）只能事后提醒，无法事前拦截，也不受 Git 保护追踪。
  - 藏在脚本或 shell 别名里的 git 命令无法识别。
  - 会话异常崩溃后，其文件占用会在超时后（默认 10 分钟）自动释放。
  - Claude Code 限制后台连续唤醒次数；Antigravity 缺少“等待用户”和“已结束”事件。
  - 目前仅支持 `x86-64`（`amd64`）。

</details>

<details>
<summary><strong>从源码构建、测试与自动发版</strong></summary>

纯标准库 Go（Go 1.24+，零第三方依赖）：

```bash
git clone https://github.com/Mostro-Complexity/swarm-bridge.git
cd swarm-bridge
go test -race ./... && go vet ./... && GOOS=windows go vet ./...
scripts/build.sh
```

纯 Linux 也可直接 `go install github.com/Mostro-Complexity/swarm-bridge/cmd/swarm-bridge@latest`（Windows + WSL 2 建议使用 Release 安装包或 `scripts/build.sh` 以内嵌 Linux 负载）。

- 跨平台测试套件（`e2e.py`、`e2e_msg.py`、`e2e_v3.py`、`e2e_install.py`）在 GitHub Actions 的 Ubuntu 与原生 Windows 上自动运行。
- 本机依赖测试（`e2e_wsl.py`、`e2e_claude.py`、`e2e_codex.py`、Windows 副本试装）可运行 `python3 -I scripts/verify_host.py` 在临时目录里一键安全执行。
- **版本号规则（`X.Y.Z`）**：日常更新仅递增最后一位（`0.3.0` → `0.3.1` → `0.3.2`）；如需测试预发布则加后缀（如 `v0.3.1-rc.1`）。详见 [docs/releasing.md](docs/releasing.md) 与 [CHANGELOG.md](CHANGELOG.md)。

</details>

---

## 许可证

[MIT](LICENSE)
