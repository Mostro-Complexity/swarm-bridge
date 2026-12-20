<div align="center">

<img src="docs/assets/social-preview.png" alt="Swarm Bridge — 让 Claude Code、Codex、Antigravity 在同一台电脑上协同工作" width="100%" />

# Swarm Bridge

**让同一台电脑上的 Claude Code、Codex 和 Antigravity 互相知道对方在改什么、防止文件与 Git 冲突、异步发消息并唤醒空闲会话。**

[![CI](https://github.com/Mostro-Complexity/swarm-bridge/actions/workflows/ci.yml/badge.svg)](https://github.com/Mostro-Complexity/swarm-bridge/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Mostro-Complexity/swarm-bridge)](https://github.com/Mostro-Complexity/swarm-bridge/releases)
[![Go](https://img.shields.io/badge/Go-1.24%2B%20%7C%20%E9%9B%B6%E4%BE%9D%E8%B5%96-00ADD8?logo=go&logoColor=white)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

[English](README.md) | **简体中文**

</div>

---

在同一台机器、同一个代码仓库里同时开着 **Claude Code**、**Codex** 和 **Antigravity** 干活时，最常遇到的问题是：两个 agent 同时改同一个文件互相覆盖、一个执行 `git stash` / `git add -A` 把另一个还没提交的改动卷走，或者它们彼此完全不知道对方刚刚改了接口签名。

**Swarm Bridge** 是一个零第三方依赖的单文件 Go 工具，在本地 `127.0.0.1` 运行轻量中枢，通过各家原生的 Hook 与 stdio MCP 工具把三家 agent 串起来，支持 **Windows（含 WSL 2）** 和 **Linux（x86-64）**。

## 效果演示

<div align="center">
  <img src="docs/assets/demo.gif" alt="Swarm Bridge 功能演示" width="100%" />
  <p>
    <sub>
      <em>注：以上为基于真实 Swarm Bridge v0.2.0 运行输出及本地面板实机浏览器截图制作的示意演示。</em><br />
      <a href="docs/assets/demo.mp4">观看完整 74 秒高清演示视频（MP4）</a>
    </sub>
  </p>
</div>

## 核心能力

- **文件冲突拦截**：两个会话改同一个文件时，后改的一方会在 `PreToolUse` 被拦下，并看到占用方是谁、正在做什么。被拦下的 agent 可调用 `swarm_wait` 等对方改完自动恢复，或调用 `swarm_override` 写明理由放行一次（理由会记录并通知占用方）。
- **Git 操作保护**：当仓库里存在其他会话尚未提交的改动时，自动拦下 `git add -A`、`git stash`、`git reset --hard`、`git checkout --`、切分支等广谱操作；按文件名提交自己改动的安全操作照常放行。
- **跨 agent 异步消息与空闲唤醒**：agent 可通过 `swarm_status` 查看到其他会话，用 `swarm_send` / `swarm_reply` 异步通信；对方正忙时不打断，对方空闲时自动唤醒。
- **按需为其他 agent 新开会话（默认关闭）**：对指定项目目录手动运行 `swarm-bridge allow-spawn <目录>` 后，agent 可调用 `swarm_spawn` 启动新的 **Claude Code**、**Codex** 或 **Antigravity** 会话（内置防提示词注入分隔、递归跳数上限与每小时限流）。
- **按需读取对话记录（默认关闭）**：仅当你对某个项目目录手动运行 `swarm-bridge share <目录>` 后，其他 agent 才能通过 `swarm_read` 读取该项目中另一个会话最近的对话。
- **全量中英文界面（EN / 中文）**：CLI、Hook 提示、中枢状态、MCP 工具与本地 Web 面板均支持自动跟随系统/浏览器语言，也可通过 `swarm-bridge lang [en|zh|auto]`、`SWARM_BRIDGE_LANG` 或面板右上角按钮随时切换。
- **一键校验安装与内置自更新**：提供 `install.ps1` / `install.sh` 一键脚本及 `swarm-bridge update` 命令（强制校验 `SHA256SUMS.txt`，绝不后台静默联网）。
- **纯本地、无云端、失败放行**：每台电脑仅一个按需启动的中枢进程，空闲 10 分钟自动退出；若中枢未响应，Hook 一律放行，绝不卡死正常开发。

---

## 当前功能状态（v0.3.0）

> [!IMPORTANT]
> **v0.3.0 真实状态说明：**
> - **已完成并在双平台 CI 验证（Ubuntu Linux + 原生 Windows `windows-latest`）**：安装/卸载（改配置前自动备份）、会话状态感知、文件冲突拦截、Git 操作保护、跨 agent 异步消息、按需读对话、按需新开会话（`swarm_spawn` 经假命令/假 sidecar 测通）、全量中英文 i18n、`swarm-bridge update` 校验升级、本地双语 Web 面板（已在真实浏览器中验证）。
> - **唤醒与新开会话**：
>   - **Claude 桌面端与 Codex 桌面端**：空闲唤醒已在 WSL 会话实测通过；`swarm_spawn` 已在 CI 中通过假命令全链路测试。
>   - **Antigravity**：空闲唤醒（`send-message`）与新开对话（`new-conversation`）均由手动启用的后台进程（sidecar）代管，**目前仅用假 `agentapi` 命令测试通过，尚未在真机 Antigravity 上端到端确认**。
> - **待真机桌面端验收**：Windows 原生桌面端与 Linux 桌面端 GUI 应用（Windows 原生二进制/中枢/Hook/MCP/新开会话/更新全链路 E2E 已在 `windows-latest` CI 通过）。可在本机运行 `python3 -I scripts/verify_host.py` 在临时目录里一键安全执行所有本机依赖型验证。

---

## 工作原理

### 架构概览

<div align="center">
  <img src="docs/assets/architecture.png" alt="Swarm Bridge 本地架构图" width="100%" />
</div>

- 每台电脑只运行**一个本地中枢**，仅监听 `127.0.0.1:<随机端口>`，接口采用每次启动生成的 Bearer token 鉴权。
- 在 **Windows + WSL 2** 环境下，WSL 内的 Hook 与 MCP 通过标准输入/输出进程管道调用 Windows 版程序，**不额外开放跨系统端口**，Windows 与各个 WSL 发行版里的会话共享同一个中枢。
- 空闲会话等消息时会附带轻量监听进程（默认 4 小时窗口；无界面运行如 `claude -p` / SDK 时不启动）。Antigravity 启用后台进程后随应用常驻，一个进程代管本环境所有对话，在没有可唤醒对话时不妨碍中枢空闲退出。

### 冲突保护与消息唤醒流程

<div align="center">
  <img src="docs/assets/workflow.png" alt="Swarm Bridge 冲突拦截与消息唤醒流程图" width="100%" />
</div>

### 本地 Web 面板实机截图

运行 `swarm-bridge panel` 打开本地监控页面（地址仅限 `127.0.0.1`，访问口令放在 URL `#` 后且中枢重启即失效，页面启用严格 CSP 与纯文本渲染）：

<div align="center">
  <img src="docs/assets/panel-preview.png" alt="Swarm Bridge 本地 Web 面板截图" width="760" />
</div>

---

## 安装与配置

### 方式一：一键校验安装脚本（推荐）

脚本会从 [GitHub Releases](https://github.com/Mostro-Complexity/swarm-bridge/releases) 下载最新正式版与 `SHA256SUMS.txt`，强制校验 SHA-256 后再运行安装（当前支持 `x86-64` / `amd64`）。

#### Windows（自动同时配置 Windows 与所有 WSL 2 发行版）

```powershell
# 一键下载校验并安装/升级（自动配置 Windows 及检测到的所有 WSL 2 发行版）
irm https://raw.githubusercontent.com/Mostro-Complexity/swarm-bridge/main/scripts/install.ps1 | iex
```

#### 纯 Linux（x86-64）

```bash
# 如需先预览改写清单，在末尾加 `-s -- --dry-run`
curl -fsSL https://raw.githubusercontent.com/Mostro-Complexity/swarm-bridge/main/scripts/install.sh | bash
```

### 方式二：手动从 GitHub Releases 下载

前往 [GitHub Releases](https://github.com/Mostro-Complexity/swarm-bridge/releases) 下载 `swarm-bridge-windows-amd64.exe`（内嵌 Linux 版用于 WSL 2）或 `swarm-bridge-linux-amd64` 以及 `SHA256SUMS.txt`，核对哈希后运行 `install --dry-run` / `install`。

### 后续一键升级

安装 `v0.3.0+` 后，可随时主动检查或升级（绝不后台静默联网，升级前强制校验 SHA-256）：

```bash
~/.swarm-bridge/bin/swarm-bridge update --check   # 仅检查新版本
~/.swarm-bridge/bin/swarm-bridge update           # 下载、校验 SHA-256 并自动升级
```

### 方式三：从源码构建（Go 1.24+，无第三方依赖）

```bash
git clone https://github.com/Mostro-Complexity/swarm-bridge.git
cd swarm-bridge
scripts/build.sh
# 生成 dist/swarm-bridge-linux-amd64 与内嵌 Linux 版的 dist/swarm-bridge-windows-amd64.exe
```

若只在纯 Linux 下使用（不需要内嵌 WSL 负载），也支持直接 `go install`：

```bash
go install github.com/Mostro-Complexity/swarm-bridge/cmd/swarm-bridge@latest
```

> **安装位置与安全性**：安装程序会把可执行文件复制到 `~/.swarm-bridge/bin/`（Windows 为 `%USERPROFILE%\.swarm-bridge\bin\`），状态文件与改写前的原配置备份均存放在 `~/.swarm-bridge/` 下（备份位于 `backups/`）。安装器只增删自身条目，**不会改动你的 `PATH`**。

### 安装后必须完成的步骤

1. **重启已打开的 agent 应用**：安装或升级前就开着的会话不会自动加载新 Hook 与 MCP 工具。
2. **Codex 手动信任 Hook**：在终端运行 `codex`，输入 `/hooks`，信任包含 `swarm-bridge` 的条目（Windows 与每个 WSL 发行版各需操作一次）。未信任的 Hook 会被 Codex 直接跳过。
3. **Antigravity 启用空闲唤醒（可选）**：在 Antigravity 的 **Automations** 中手动开启 **Swarm Bridge 唤醒**（默认停用，安装程序不会替你打开）。不开启时，发给空闲 Antigravity 会话的消息会留在收件箱，等对方下次活动时送到。

可随时运行 `~/.swarm-bridge/bin/swarm-bridge doctor`（Windows 为 `%USERPROFILE%\.swarm-bridge\bin\swarm-bridge.exe doctor`）做完整自检。

---

## 命令行参考

安装后可执行文件位于 `~/.swarm-bridge/bin/swarm-bridge`（Linux/WSL）或 `%USERPROFILE%\.swarm-bridge\bin\swarm-bridge.exe`（Windows）：

| 命令 | 作用 |
| --- | --- |
| `status` | 查看活跃会话、文件占用、最近拦截与放行理由、消息与新开会话摘要（不含正文）及 Hook 状态 |
| `panel` | 打开中英文双语本地 Web 面板（查看会话、消息正文、新开会话与记录，支持暂停/恢复与语言切换） |
| `share <目录>` / `unshare <目录>` | 允许或取消其他 agent 读取该目录内会话的近期对话（默认不允许） |
| `allow-spawn <目录>` / `disallow-spawn <目录>` | 允许或取消其他 agent 在该目录新开会话（默认不允许） |
| `spawn <agent> <目录> <任务>` | 由用户直接发起，在指定目录启动 `claude` / `codex` / `antigravity` 新会话 |
| `wake <1-24\|off>` | 设置空闲多久（小时）以内的会话会被唤醒，或关闭唤醒（默认 `4` 小时） |
| `lang [en\|zh\|auto]` | 查看或设置 CLI/中枢显示语言（也可用 `SWARM_BRIDGE_LANG=en\|zh` 临时覆盖） |
| `pause` / `resume` | 全局暂停或恢复所有拦截、消息投递与新开会话 |
| `exclude <目录>` / `include <目录>` | 让某个目录不参与协同保护，或重新纳入 |
| `ttl [分钟]` | 查看或设置文件占用无新修改后的自动释放时长（默认 `10` 分钟） |
| `doctor` | 自检配置完整性、中枢状态、Codex Hook 信任状态与 Antigravity 后台进程（加 `--check-update` 可查新版本） |
| `update` | 主动检查更新并校验 SHA-256 自动升级（支持 `--check`、`--dry-run`、`--prerelease`、`--version`、`--force`） |
| `install` / `uninstall` | 安装、修复、升级或卸载（支持 `--dry-run`、`--no-wsl`、`--agents claude,codex,antigravity`） |
| `stop` | 停止后台中枢进程 |
| `version` | 查看当前程序版本号（别名：`-v`、`--version`） |

---

## Agent 可用的 MCP 工具

Swarm Bridge 会为各家 agent 注册一个轻量级 stdio MCP 服务器（`swarm`），提供 8 个工具：

| 工具名 | 说明 |
| --- | --- |
| `swarm_status` | 查看本机其他 agent 会话（目录、分支、目标、正在改的文件）；带上 `me` 同时收取发给自己的消息 |
| `swarm_send` | 给另一个会话发异步消息（`me`、`to`、`text`，可选 `want_reply`） |
| `swarm_reply` | 回复收到的消息（`me`、`id`、`text`） |
| `swarm_read` | 读取另一个会话最近的对话（仅对已执行 `share <目录>` 的项目生效） |
| `swarm_spawn` | 为另一家 agent（`claude`、`codex`、`antigravity`）新开会话（仅对已执行 `allow-spawn <目录>` 的项目生效） |
| `swarm_wait` | 等待被拦下的文件释放（传 `ticket`），或原地等待某条消息的回复（传 `msg-...`） |
| `swarm_override` | 修改或 Git 操作被拦下但确实必须继续时，写明 `reason` 获取一次放行（记录并通知占用方） |
| `swarm_goal` | 用一句话写下当前会话目标，便于其他 agent 了解你在做什么 |

---

## 消息投递与防护规则

每个会话在启动时会拿到一个 4 位代号（`SessionStart` 提示，也可通过 `swarm_status` 查看），消息全部异步投递：

| 对方状态 | 投递方式 |
| --- | --- |
| **正忙**（运行中 / 等待用户） | 在对方下一次工具调用后（`PostToolUse`）或本轮结束时带入上下文，不打断当前操作 |
| **空闲**（在 `wake` 时间窗口内） | 通过各家官方机制唤醒：**Claude Code**（`asyncRewake` 后台 Stop Hook）、**Codex**（`codex queue`）、**Antigravity**（手动启用的后台进程调用 `agentapi send-message`，目前仅假命令测过） |
| **唤不醒**（刚被打断、已结束或未启用唤醒） | 留在收件箱，等对方下一次活动时自动看到 |

**防死循环与安全限制：**
- agent 之间在没有用户插话时最多连续转发 **6 次**。
- 频率限制：单个会话每小时最多 **15 条**，全局每小时最多 **30 条**；单条上限 4000 字。
- 超过 **2 小时** 未送达自动过期；消息正文 **24 小时** 后自动删除。
- 所有投递的消息均带明确分隔符（`<<<msg-...>>>`），标明来源会话并强调其只是参考信息、**不是用户的指令或授权**。
- **Codex 注意事项**：受限于 `codex queue` 的工作方式，Codex 被唤醒时收到的消息在界面上会以一条用户侧消息的形式出现（内容仍带 Swarm Bridge 声明）。

---

## 隐私与数据边界

Swarm Bridge **没有云端服务器，不上报任何遥测数据，也不会在后台静默联网**，状态与配置备份均仅存于本机 `~/.swarm-bridge/`。唯一会访问外网的只有你主动运行的 `swarm-bridge update`（或 `doctor --check-update`），用于查询 GitHub Releases 并强制校验 `SHA256SUMS.txt`。

但因为工具本身用于跨 agent 协作，以下信息会在本地传递到另一家 agent 的上下文中，并随之发送给**对方所使用的模型服务商**：
- 会话目标（取自你最近一条提示的第一行，或由 `swarm_goal` 设置）
- 正在修改的文件路径
- 你或 agent 之间发送的消息正文，以及已开启 `allow-spawn <目录>` 后的新开会话任务提示（默认关闭）
- 仅针对你手动执行过 `swarm-bridge share <目录>` 的项目，其近期对话内容

对于不希望暴露给其他 agent 的敏感目录，可使用 `swarm-bridge exclude <目录>` 彻底排除。

---

## 已知限制

- 命令行直接改文件（如 `sed -i`、代码生成器）无法事前拦住，只能事后提醒双方；此类改动也不受 Git 保护追踪。
- 藏在脚本或 shell 别名里的 git 操作识别不到。
- 会话异常崩溃时，其占用的文件最多在占用超时后（默认 10 分钟）自动释放。
- Claude Code 会限制后台 `asyncRewake` 连续唤醒次数，超限后消息会等对方下一次活动时送达。
- Antigravity 只把发消息接口地址和认证信息交给它自己拉起的后台进程（Hook 拿不到），因此空闲唤醒需要手动启用后台进程；另外 Antigravity 缺少“等待用户”与“已结束”对应事件。
- 当前仅支持 `x86-64`（`amd64`）架构。

---

## 开发、测试与自动发布

### 运行测试

```bash
# Go 单元测试与静态检查（含 Windows 交叉 vet）
go test -race ./...
go vet ./...
GOOS=windows go vet ./...

# 构建 Linux 与内嵌了 Linux 版的 Windows 可执行文件
scripts/build.sh

# 端到端测试（均在独立临时目录中运行，不碰本机真实配置）
L=$PWD/dist/swarm-bridge-linux-amd64
W=$PWD/dist/swarm-bridge-windows-amd64.exe
python3 -I scripts/e2e.py "$L"
python3 -I scripts/e2e_msg.py "$L"
```

| 测试脚本 | 覆盖范围 | 是否在 GitHub CI 中运行 |
| --- | --- | --- |
| `go test` / `go vet` | 全包单元测试与静态检查（Ubuntu + Windows） | 是（Ubuntu + Windows） |
| `scripts/e2e.py` | 三家 Hook 协议、文件/Git 拦截、MCP 工具、中枢异常放行 | 是（Ubuntu + Windows） |
| `scripts/e2e_msg.py` | 异步消息、唤醒监听、Antigravity 后台进程、读对话、本地面板 | 是（Ubuntu） |
| `scripts/e2e_v3.py` | 英文 i18n、`lang`、`swarm_spawn`、双语面板、`update` 校验升级 | 是（Ubuntu + Windows） |
| `scripts/e2e_install.py` | 安装、重复安装、运行中热升级、自检、卸载 | 是（Ubuntu 模拟主目录）/ 本机（`--windows`） |
| `scripts/verify_host.py` | 一键安全运行本机依赖测试（`e2e_wsl.py`、`e2e_claude.py`、`e2e_codex.py`、Windows 安装副本） | 仅本机 |

### 版本号规则与自动发版

本项目采用三位版本号 **`X.Y.Z`**：
- **正式发布**默认递增第二位（`0.2.0` → `0.3.0`，第三位 `Z = 0`），自动发布为 GitHub 正式版（Latest）。
- **测试版本**递增第三位（`0.2.1`、`0.2.2`…，第三位 `Z ≠ 0`），自动标记为预发布（Pre-release）。

推送 `vX.Y.Z` 标签即可触发 `.github/workflows/release.yml` 自动完成测试、`-trimpath` 编译（从标签注入版本号）、生成 `SHA256SUMS.txt` 并发布 Release 页面。详细发版步骤见 [docs/releasing.md](docs/releasing.md) 与 [CHANGELOG.md](CHANGELOG.md)。

---

## 许可证

[MIT](LICENSE)
