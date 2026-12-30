# Nekomari

[English](./README.md) | [简体中文](./README_zh-cn.md)

> ### 🐱 Nekomari 是 [Komari](https://github.com/komari-monitor/komari) 的 fork
>
> **基线版本：`1.5.0-fix1`（commit `0ca87aa`，2026-09-14）** —— 上游归档前发布的最后一个版本。
> 上游仓库已 **归档**、不再维护；Nekomari 在其基础上继续开发新功能。
> 完整的来源说明与改动清单见 **[FORK.md](./FORK.md)**。
>
> 从上游继承的部分沿用 MIT；Nekomari 新增的部分另见文末[许可证](#许可证)。原始版权声明 `Copyright (c) 2025 Komari Moniter` 已在 `LICENSE` 与 `NOTICE` 中**原样保留**。

Nekomari 是一款轻量级的自托管服务器监控工具 —— Komari 的持续维护版本。它支持通过 Web 界面查看服务器状态，并通过轻量级 Agent 收集数据。

> [!WARNING]
> Nekomari 是一款自托管的监控/控制程序，仅应部署在你拥有或已获得授权管理的系统上。在未获授权的情况下部署、访问、持久化、执行命令及从事其他滥用行为，用户需要自行承担部署和使用的责任。开发者不对未经授权或滥用行为及其后果承担责任。

## Nekomari 相对上游新增了什么

| 改动 | 状态 |
|---|---|
| **`netcheck`** —— 多协议可达性自检（DNS + ICMP + TCP），直接告诉你目标该用哪种探测类型 | ✅ 已可用 |
| 延迟监测任务类型 **`auto`** —— 先探一次，用目标真正应答的协议 | ✅ 已可用 |
| 延迟监测任务类型 **`dual`** —— 同一周期内 ICMP 与 TCP 各测一次，「只答 TCP」会显示成 `ICMP 100% / TCP 2ms`，而不是一片 100% 丢包 | ✅ 已可用 |
| 延迟任务的**参考目标** —— 同时探测本机网关，用来区分「本机/内网问题」和「上游线路问题」 | ✅ 已可用 |
| **基线告警** —— 与规则自身的历史 P95 比较，不必为每台机器手调一个绝对阈值 | ✅ 已可用 |
| **备份新鲜度指标**（`backup.age_seconds` / `backup.ok`）—— 备份停了会告警，而不只是主机掉线才告警 | ✅ 已可用 |
| **IP 信息接口**（`/api/*/ip-info/v1`）—— 归属地、ASN、网络类型与 Globalping 延迟，供主题渲染 IP 面板 | ✅ 已可用 |
| **`/metrics`** —— 以 Prometheus 文本格式导出面板自己的指标库；标签、单位与计数器类型均与界面绘图所用的同一张定义表核对过 | ✅ 已可用 |
| **证书清单** —— 所有 HTTP 探测到的证书汇总在一张表里，到期前 7、3、1 天各提醒一次，每档有独立的冷却时间；超过 24 小时的读数会被丢弃，而不会当成当前状态显示 | ✅ 已可用 |
| **状态徽章**（`/api/badge/<uuid>/status.svg`）—— 可放进 README 的 shields 风格 SVG；只显示状态，不显示面板无法证明的可用率百分比 | ✅ 已可用 |
| **按地址族调度** —— 没有 IPv4 的节点在 IPv4 字面量目标上会被跳过，而不是报一条恒定的 100% 丢包；那是结构上做不到，不是故障 | ✅ 已可用 |
| 单仓结构 —— 服务端 + `frontend/` + `agent/` 合并到一个仓库 | ✅ |
| 自带主题打包器（`tools/zstdpack`）—— 无需 `zstd` CLI 即可构建（Windows 上尤其实用） | ✅ |
| 一键构建脚本（`build.sh`） | ✅ |

### 20 秒看懂 `netcheck`

监控任务对目标只用**一种**协议探测（ICMP / TCP / HTTP）。**选错协议就会得到恒定的 100% 丢包** —— 看起来像宕机，实际是协议不匹配。`netcheck` 让你提前知道该选哪种：

```
$ ./nekomari netcheck 1.51.3.134

ICMP 探测 (3 次, 单次超时 3s)
  ✗ 收 0/3  丢包 100%   —— 目标不响应 ICMP
TCP 探测 (单次超时 3s)
  ✗ 22     不可达
  ✓ 80     开放   (握手 2 ms)
  ✓ 443    开放   (握手 2 ms)
----------------------------------------------------------
判定: 仅 TCP 可达（不响应 ICMP）
建议: 该目标【不响应 ICMP】，但 TCP:80,443 可用。监测任务必须选 tcp，
      目标写成 host:port（例如 1.51.3.134:80），否则会 100% 超时。
```

以上是命令实际的中文输出，省略了开头的目标与 DNS 部分。

它还会刻意区分 **「权限不足」与「目标不可达」** —— 否则非特权环境下的 ICMP 失败会得出**完全相反**的结论。

## 特性

以下是 Nekomari 从 Komari 继承的基础能力：

- **实时监控** —— 秒级数据展示。
- **轻量** —— 占用极低，小机器也能跑。
- **自托管** —— 数据留在自己的机器上。
- **Web 界面** —— 提供前台展示与后台管理两套面板。
- **可扩展** —— 支持自定义主题与插件。

## 快速开始

### 直接下载产物

从 [Releases](https://github.com/Aone2233/Nekomari/releases) 下载。每个版本都提供
服务端与探针，覆盖 `linux/amd64`、`linux/arm64`、`windows/amd64`；探针另有 macOS 版
（`darwin/amd64`、`darwin/arm64`）。同时附带 `SHA256SUMS.txt`。

```bash
./nekomari-linux-amd64 server          # 打开 http://localhost:25774 完成安装
./komari-agent-linux-amd64 -e https://你的面板 -t <token>
```

探针产物的文件名在 v1.8.1 之后有过变化：`v1.7.30`、`v1.8.0` 和 `v1.8.1` 发布的是
`manual-komari-agent-*`；**v1.8.2 及以后的版本发布的是 `komari-agent-*`**，也就是上面命令
所用的名字。请以你下载的那个版本里实际的文件名为准，两种写法不会同时出现在一个版本里。
探针的自更新只查找 `komari-agent-*`，因此能更新用上面命令安装的节点，但更新不了用
`manual-` 前缀版本安装的节点，后者仍需手动安装一次。

从 v1.8.2 之后，新版本都以预发布（prerelease）形式发布，不会移动 GitHub 的 Latest（仍是
`v1.8.2`），也不会移动两个 Docker 浮动标签（面板的 `latest` 仍是 v1.8.0），所以请选用带
版本号的面板镜像，例如 `ghcr.io/aone2233/nekomari:v1.8.33`。请先升级面板、再升级探针，
否则旧面板会把新探针上报的「未知」探测结果当成丢包。从 v1.8.2 起，每个标签在发布前还必须
加入 `.github/workflows/release.yml` 的允许清单；不在清单里的标签会让发布任务直接失败，
不会产出任何文件。详见 [docs/RELEASING.md](./docs/RELEASING.md)。

### Docker

```bash
docker run -d --name nekomari \
  -p 25774:25774 \
  -v nekomari-data:/app/data \
  ghcr.io/aone2233/nekomari:latest
```

多架构（`linux/amd64`、`linux/arm64`），可匿名拉取。镜像里的二进制与 Release
附件是同一份。

> [!IMPORTANT]
> **务必带 `-v`。** 镜像声明了 `VOLUME /app/data`，所以不带 `-v` 运行时 Docker 会
> 创建一个**匿名卷**。而更新镜像意味着重建容器，新容器会挂上**另一个**匿名卷 ——
> 面板于是以空数据目录启动、重新显示安装向导。**数据没有被删除，只是成了没人引用
> 的孤儿卷**，但从外部看和「一升级设置就被初始化」完全一样。
>
> 命名卷（`-v nekomari-data:/app/data`，如上）或绑定挂载
> （`-v /opt/nekomari/data:/app/data`）都可以。服务端启动时若检测到匿名卷，会在
> 日志里明确警告。

用 Compose 的话：

```yaml
services:
  nekomari:
    image: ghcr.io/aone2233/nekomari:latest
    restart: unless-stopped
    ports:
      - "127.0.0.1:25774:25774"   # 只监听回环，公网入口交给反向代理
    volumes:
      - ./data:/app/data
    environment:
      TZ: Asia/Shanghai
```

探针持有长连接 WebSocket，所以前面的反向代理必须放行升级头 —— 可参考
[deploy/nginx-nekomari.conf](./deploy/nginx-nekomari.conf)。

### 从源码构建

需要 Go（版本见 `go.mod`）、Node 22+，以及 C 工具链 —— 服务端通过 CGO 链接
SQLite，所以 `CGO_ENABLED=0` 构建不出来。

```bash
./build.sh          # 前端 -> 内嵌主题 -> 服务端 -> 探针
```

`build.sh` 会依次执行全部五个步骤，主题打包器也包括在内，因此不依赖外部的 `zstd` 命令。

### 安装说明

安装向导会要求填写 **指标库 DSN**（默认 SQLite）。基础软件的 Docker 与部署方式
可参考[安装文档](https://www.komari.wiki/en/install/quick-start) —— 那份文档描述的是
Komari，也就是 Nekomari 的基座；两者不一致之处，以本仓库的 `docs/` 为准。

要接入节点，从 [Releases](https://github.com/Aone2233/Nekomari/releases) 下载探针并指向你的
面板即可。Linux 主机可以直接用 `deploy/install-node-agent.sh`，它会一并完成校验和检查与
systemd 单元的安装。

## 文档

| 文档 | 内容 |
|---|---|
| [FORK.md](./FORK.md) | 来源、基座 commit、完整改动清单 |
| [CHANGELOG.md](./CHANGELOG.md) | 每个版本改了什么，以及为什么 |
| [CONTRIBUTING.md](./CONTRIBUTING.md) | 如何构建、测试与提交改动 |
| [docs/SILENT-FAILURES.md](./docs/SILENT-FAILURES.md) | 系统已知有问题、却没告诉用户的地方 |
| [docs/OPEN-WORK.md](./docs/OPEN-WORK.md) | 未完成的事、待决事项，以及会再次踩到的坑 |
| [docs/HANDOFF-DSH-2026-10-27.md](./docs/HANDOFF-DSH-2026-10-27.md) | v1.7.4 交付的交接记录（有日期）：证据、后续的限定工作、操作边界 |
| [docs/DSH-REVIEW-2026-10-27.md](./docs/DSH-REVIEW-2026-10-27.md) | 对 dsh 交付的 v1.7.5 的评审、跨数据库后端恢复的发现，以及限定范围的修正 |
| [docs/SLA-COVERAGE.md](./docs/SLA-COVERAGE.md) | `Presence.Coverage` 衡量的是什么：实际观测到的时间跨度，而不是所请求的窗口 |
| [docs/METRIC-RECOVERY-STARTUP.md](./docs/METRIC-RECOVERY-STARTUP.md) | 恢复后的指标库为何可能超过启动时限，以及限制其耗时的查询计划修复 |
| [docs/RELEASING.md](./docs/RELEASING.md) | 如何发版，以及两个容易踩的坑 |
| [docs/TESTING.md](./docs/TESTING.md) | 哪些测试是密闭的，哪些需要 root 或 IPv6 |
| [docs/DEPLOY-OC424.md](./docs/DEPLOY-OC424.md) | 公开部署实例：拓扑、数据恢复、节点重新接入 |
| [docs/DEPLOY-VERIFICATION.md](./docs/DEPLOY-VERIFICATION.md) | 在一台测试机上做部署验证，以及它发现了什么 |
| [docs/RETIRE-CF-PROBE.md](./docs/RETIRE-CF-PROBE.md) | 退役上一套监控栈，以及如何回滚 |
| [docs/SECRETS.md](./docs/SECRETS.md) | 「凭据不入库」的规矩，以及 token 泄漏事件记录 |
| [docs/API-KEYS.md](./docs/API-KEYS.md) | 限定范围的 API 密钥：生命周期、确切权限、旧调用方的迁移与回滚条件 |
| [docs/HERMES-NODE-CLIENT.md](./docs/HERMES-NODE-CLIENT.md) | 只读取元数据的 Hermes 命令行工具、在所有者终端上隐藏输入的密钥交接，以及尚余的线上切换步骤 |
| [docs/CLIENT-TOKEN-ROTATION.md](./docs/CLIENT-TOKEN-ROTATION.md) | 仅限登录会话的探针 token 轮换、旧 token 的停用边界、独立恢复与兼容条件 |
| [docs/V1.7-CUTOVER-READINESS.md](./docs/V1.7-CUTOVER-READINESS.md) | v1.7 切换的交付证据、当时的条件，以及尚待所有者验收与交接的部分 |
| [docs/ENCRYPTED-BACKUPS.md](./docs/ENCRYPTED-BACKUPS.md) | 只持有接收方公钥的备份工具、每夜加密备份计划与隔离恢复的约定 |
| [docs/MAC-WAN-RECOVERY.md](./docs/MAC-WAN-RECOVERY.md) | 在线密钥保管、切换前后的真实加密恢复，以及所有者报告的离线副本 |
| [docs/IP-INFO-API.md](./docs/IP-INFO-API.md) | `/api/*/ip-info/v1` 契约、上游数据源与缓存 |
| [docs/TRUST-BUDGET-DESIGN.md](./docs/TRUST-BUDGET-DESIGN.md) | 每个节点一个数字，由服务端根据已存数据计算；以及在它可信之前必须修复的四个缺陷 |
| [deploy/README.md](./deploy/README.md) | 各运维脚本做什么，以及为什么有些主机要单独处理 |

上表是值得先读的短名单。`docs/` 顶层的其余文档都列在下面，用的是各文档自己的标题，所以
多为英文（[`docs/audits/`](./docs/audits/README.md) 下的有日期记录会检查死链，但不列出：它们是快照，不是地图）。
要知道「还有什么没做完」，只看 `docs/OPEN-WORK.md`。`script/docs-index.mjs` 负责重新生成这份
列表；有文档漏列、仓库的 Markdown 里有相对链接指向不存在的文件，或本文件与 `README.md` 的
章节、表格、链接不再一致时，CI 会失败。

<!-- docs-index:start -->
- [Admin Tools Navigation](./docs/ADMIN-TOOLS-NAVIGATION.md)
- [Agent footprint, and the smallest server it will run on](./docs/AGENT-FOOTPRINT.md)
- [Saved load-alert rule preview](./docs/ALERT-RULE-PREVIEW.md)
- [Authentication hardening](./docs/AUTH-HARDENING.md)
- [Off-host backup health (v1.7.3)](./docs/BACKUP-HEALTH.md)
- [50-node capacity and memory gate](./docs/CAPACITY-50NODE.md)
- [v1.8 compatibility policy](./docs/COMPATIBILITY-V1.8.md)
- [React Compiler migration ledger](./docs/COMPILER-MIGRATION-2026-09-23.md)
- [Go 1.27.3 Security Build](./docs/COMPILER-SECURITY-1273.md)
- [Container data mount warning](./docs/DATA-MOUNT-WARNING.md)
- [Remote execution history: design and safety contract](./docs/EXEC-HISTORY-DESIGN.md)
- [v0.1.21 follow-up to DSH's v0.1.20](./docs/FOLLOWUP-v0.1.21.md)
- [v0.1.22: frontend state and browser review](./docs/FOLLOWUP-v0.1.22.md)
- [v0.1.23: review and next changes](./docs/FOLLOWUP-v0.1.23.md)
- [v0.1.25: post-release review and next work](./docs/FOLLOWUP-v0.1.25.md)
- [Traffic forecast direction integrity](./docs/FORECAST-DIRECTIONS.md)
- [GeoIP empty-country cache](./docs/GEOIP-EMPTY-COUNTRY.md)
- [GeoIP configuration reload](./docs/GEOIP-RELOAD.md)
- [Health review — 2026-09-19 (v0.1.10)](./docs/HEALTH-REVIEW-2026-09-19.md)
- [改进审计 — 2026-10-13](./docs/IMPROVEMENT-AUDIT-2026-10-13.md)
- [Nekomari long-term plan (2026-10-20 onward)](./docs/LONG-TERM-PLAN.md)
- [MAC-WAN backup receiver (updated 2026-11-05)](./docs/MAC-WAN-BACKUP.md)
- [Metric CSV exports](./docs/METRIC-CSV-EXPORT.md)
- [Nekomari Mint extension](./docs/MINT-THEME.md)
- [监控准确性修复与验收记录](./docs/MONITORING-ACCURACY-FIXES-2026-09-30.md)
- [Nekomari 监控数据准确性审查](./docs/MONITORING-ACCURACY-REVIEW-2026-09-30.md)
- [Next improvements after v0.1.19](./docs/NEXT-REVIEW-v0.1.19.md)
- [OAuth integration, admission, and numeric identity migration](./docs/OAUTH-INTEGRATION.md)
- [Offline notifications: maintenance and grace](./docs/OFFLINE-MAINTENANCE-GRACE.md)
- [Nekomari 优化推荐报告](./docs/OPTIMIZATION-RECOMMENDATIONS-2026-09-26.md)
- [Optimization review — 2026-09-22](./docs/OPTIMIZATION-REVIEW-2026-09-22.md)
- [OVH retirement security and backup follow-up (2026-10-28)](./docs/OVH-RETIREMENT-2026-10-28.md)
- [Panel process history](./docs/PANEL-HISTORY.md)
- [Panel database connection-pool wait history](./docs/PANEL-POOL-HISTORY.md)
- [Panel load performance](./docs/PERFORMANCE.md)
- [Family-pinned hostname probes: design and safety contract](./docs/PING-DOMAIN-FAMILY-DESIGN.md)
- [Family-pinned rollback research (experimental, not a runbook)](./docs/PING-FAMILY-ROLLBACK-DRAFT.md)
- [Family-pinned probes: transport fencing design](./docs/PING-FAMILY-TRANSPORT-DESIGN.md)
- [Probe data contract (v1.8 probe truth)](./docs/PROBE-DATA-CONTRACT.md)
- [Probe fan-out ledger (G9) — design](./docs/PROBE-FANOUT-LEDGER-DESIGN.md)
- [Report payload and compression (G5) — design](./docs/PROBE-PAYLOAD-DESIGN.md)
- [v1.8.0 "Probe Truth" checklist](./docs/PROBE-TRUTH-V1.8-CHECKLIST.md)
- [Rejected approaches](./docs/REJECTED.md)
- [Resource and security boundaries (v0.1.13)](./docs/RESOURCE-HARDENING.md)
- [Project review and dependency refresh - 2026-09-22](./docs/REVIEW-2026-09-22.md)
- [Roadmap](./docs/ROADMAP.md)
- [SAO cycle-traffic rollout, 2026-11-02](./docs/SAO-CYCLE-ROLLOUT.md)
- [SLA task-generation normalization (v1.7.4)](./docs/SLA-GENERATIONS.md)
- [Structural and optimization review — 2026-09-23](./docs/STRUCTURAL-REVIEW-2026-09-23.md)
- [Default-theme cache diagnostics](./docs/THEME-CACHE-DIAGNOSTICS.md)
- [Default-theme cache history](./docs/THEME-CACHE-HISTORY.md)
- [Agent/panel traffic accounting — what was wrong, and what changed](./docs/TRAFFIC-ACCOUNTING.md)
- [Node uptime history](./docs/UPTIME-HISTORY.md)
- [v1.8 probe-truth OC424 staging acceptance (2026-11-08)](./docs/V1.8-OC424-STAGING.md)
- [v1.8.1 acceptance record (2026-11-16)](./docs/V1.8.1-ACCEPTANCE.md)
- [OC424 CPU interval comparison, 2026-11-15](./docs/V1.8.1-CPU-CALIBRATION.md)
- [HTTP phase injected-delay comparison, 2026-11-15](./docs/V1.8.1-HTTP-CALIBRATION.md)
- [Default memory accounting comparison, 2026-11-15](./docs/V1.8.1-MEMORY-CALIBRATION.md)
- [Mixed Agent address preference check, 2026-11-15](./docs/V1.8.1-MIXED-AGENT.md)
- [v1.8.1 preliminary isolated netem evidence](./docs/V1.8.1-NETEM-PRELIMINARY.md)
- [v1.8.1 original-theme public-root scan matrix](./docs/V1.8.1-THEME-MATRIX.md)
- [v1.8.1 preliminary theme browser smoke](./docs/V1.8.1-THEME-SMOKE.md)
<!-- docs-index:end -->

## 来源与致谢

Nekomari 是 **[Komari](https://github.com/komari-monitor/komari)** 的 fork，
基座为 `1.5.0-fix1`（commit `0ca87aa`）。上游已归档，本项目在其基础上继续维护。

感谢所有为 Komari 做出贡献的人 —— 见
[上游贡献者列表](https://github.com/komari-monitor/komari/graphs/contributors)。
他们不对本项目新增的任何内容负责。

**赞助与捐赠：本 fork 没有。** 上游 README 里原有的赞助商与收款码属于上游作者，
这里已刻意移除 —— 目的是不让本仓库暗示任何并不存在的背书关系或收款渠道。
如果你想支持原作者，请通过
[上游仓库](https://github.com/komari-monitor/komari)进行。

## 许可证

许可证分成两个文件，因为仓库里有一部分不归我们重新授权：

- [LICENSE](./LICENSE) —— **MIT，未作改动**：Copyright (c) 2025 Komari Moniter，逐字保留，并在
  [NOTICE](./NOTICE) 中重复。从上游继承的一切都仍按它授权。
- [LICENSE-MITNC-1.0](./LICENSE-MITNC-1.0) —— **MIT + NO CLAUDE（MITNC-1.0）**：同样宽松的授权，
  但排除 Anthropic, PBC。它覆盖 Nekomari 自己新增的部分。它不能、也没有收窄上游的 MIT 授权；
  对于作品的某一部分，如果两者冲突，以另一份许可证为准。

采用之前有两点值得知道。第一，MITNC-1.0 没有得到 OSI 认可，因为它按主体限制使用领域；而
GitHub 的检测只读 `LICENSE`，所以仓库上显示的许可证是 **MIT**，排除条款只写在上面那个文件里
（这一点是通过许可证 API 查证的，不是推测）。第二，它约束的是 Anthropic，而不是使用该助手的
人：第 2(c) 条不限制自行选择工具的独立被许可人。

第三方组件保留各自的许可证，见[第三方许可证](./docs/THIRD-PARTY-LICENSES.md)。

