# 监控与告警

## 指标采集

探针按**上报间隔**（默认 10 秒，参数 `info-report-interval`）推送指标，面板写入内置的 SQLite 时序库。指标名是 Prometheus 风格，例如：

| 指标 | 含义 |
|---|---|
| `cpu.usage` | CPU 使用率 |
| `net.total.up` / `net.total.down` | 累计网络吞吐 |
| `ping.latency_ms` | Ping 时延 |
| `ping.loss` | 丢包率 |

数据有分层降采样与保留策略，长时间留存不会把磁盘吃满。

!!! note "为什么有些指标要等一会儿才有"
    累计型指标（如流量）需要一个时间窗口才能算出速率。刚添加的节点会在第二个周期后才有曲线。

## 导出到 Prometheus { #prometheus }

`/metrics` 把面板自己的指标存储按 **Prometheus 文本格式**导出，给已有的 Prometheus / VictoriaMetrics / Grafana Agent 抓取。

**它只是导出，不是第二套查询引擎。** 写入、降采样与保留期仍然归面板，导出不计算存储里没有的值 —— 所以外部系统的曲线和面板上的曲线不会出现"同一个事实、两个数字"。

```yaml
scrape_configs:
  - job_name: nekomari
    scrape_interval: 60s
    scheme: https
    authorization:
      credentials: <带 diagnostics:read 的 API Key>
    static_configs:
      - targets: ["panel.example.com"]
```

| 要点 | 说明 |
|---|---|
| **鉴权** | 需要带 `diagnostics:read` 范围的 API Key（Prometheus 的 `authorization.credentials` 就是 Bearer），或一个已登录的会话（浏览器 / curl 用）。匿名抓取返回 401；**探针令牌返回 403** |
| **只有最新值** | 一次抓取回看 5 分钟、取每条序列的最新点。时间维度交给 Prometheus，面板不在这里重放自己的保留策略 |
| **命名** | `nekomari_` 前缀 + 基本单位（`_bytes` / `_seconds` / `_percent`）；计数器以 `_total` 结尾且类型就是 counter |
| **标签** | `node`（UUID）、`node_name`、`group`、`hidden`（仅隐藏节点出现），加上存储里已有的 tags：`mountpoint`/`device`/`fstype`（磁盘分卷）、`device_index`（GPU）、`task`（Ping / HTTP 任务） |

!!! note "为什么面板自身也在里面"
    `nekomari_panel_rss_bytes` / `nekomari_panel_heap_alloc_bytes` / `nekomari_panel_goroutines` 三行没有 `node` 标签，它们描述面板进程本身。这样在一个还没有任何节点上报的新实例上，抓取也能立刻证明"端点通了"，而不是看起来像坏掉。

!!! warning "这几个数字不能用 `rate()`"
    `nekomari_traffic_cycle_receive_bytes` / `nekomari_traffic_cycle_transmit_bytes` 是**账单周期累计值**，按你配置的换月日归零，所以它们是 gauge 而不是 counter，名字里也保留了 `cycle`。要速率用 `nekomari_network_receive_bytes_per_second`。

**节点名会变，UUID 不会。** 仪表盘用 `node` 关联、用 `node_name` 显示；反过来的写法会在你重命名一台机器时把所有历史拆成两条曲线。

指标定义表里还有一些**没有导出**的量，例如连接池等待时间和主题缓存状态。它们是诊断量，用途是排查面板自己，而不是画在舰队看板上。

## 状态徽章 { #badge }

把一个节点的**当前状态**渲染成 shields 风格的 SVG，可以贴进 README、博客或自己的状态页：

```html
<img src="https://panel.example.com/api/badge/<节点 UUID>/status.svg?label=alpha">
```

| 显示 | 含义 |
|---|---|
| `up` | 探针在线（与节点列表同一个判定，不是第二个意见） |
| `down` | 不在线 |
| `maintenance` | 在维护窗口内 —— 这一档**优先于**在线状态，否则计划内维护会被读成故障 |
| `n/a` | 节点不存在、已删除，或者它是隐藏节点而你不是已登录的读者 |

!!! warning "它不显示可用率，这是故意的"
    面板内部把 **presence**（节点有没有上报）和 **availability**（探测任务丢包）分成两件事，前者明确不叫可用率。一个停止上报的节点 presence 会掉下来，但它没有丢包证据 —— 把这种状态写成 "99.9%" 或 "0%" 都是编出来的数字。要百分比请用 [SLA 报表](#)，它会连口径一起给出。

徽章是**公开读**接口：贴图不需要登录。隐藏节点对访客只返回 `n/a`，与"节点不存在"无法区分 —— 徽章不应该证明一个隐藏节点存在。缓存 30 秒。

## 多线路 Ping

每个节点可以配**多条独立的 Ping 任务**，用来区分"目标不通"和"这条线路不通"。支持三种探测方式：

| 类型 | 用途 |
|---|---|
| **ICMP** | 最接近"网络是否可达"的答案 |
| **TCP** | 绕过 ICMP 被封的情况，探测到具体端口的握手 |
| **HTTP** | 端到端可用性，含状态码 |

TCP 时延是域名解析之后建立连接所花的时间，并非只计算线上握手报文的往返时间。
它也可能包含本机调度、首次连接时的邻居地址解析（如 ARP）或握手重传；因此冷缓存
时的首个结果可能比后续连接更高。

### 一个必须知道的限制：ICMP 需要权限 { #icmp-permission }

ICMP 探测要开 raw socket。**探针以 root 运行时没问题**，但如果它以普通用户运行（例如 systemd 用户级单元，或为了最小权限而降权），就必须满足以下之一：

```bash
# 给二进制文件能力（推荐，随二进制走）
sudo setcap cap_net_raw+ep /path/to/komari-agent-linux-amd64

# 或放宽非特权 ping socket 的取值范围
sudo sysctl -w net.ipv4.ping_group_range="0 2147483647"
```

两者都没有时，**探针会明确记录它无法发出 ICMP**，面板也会在该节点上给出警告：

> 该节点无法发出 ICMP 探测：裸 socket 与非特权 ping socket 都打不开。此节点上的 ICMP 任务显示的丢包是工具的限制，不是目标的行为。

!!! warning "这条警告值得认真对待"
    它出现时，该节点上 ICMP 任务报出的**丢包数字是假的** —— 那是工具发不出去包，不是目标不回。面板明知这一点还显示数字，所以用徽章明确标注。

    **一个容易踩的坑**：`cap_net_raw` 是**文件属性**。用 `cp` 或 `install` 替换探针二进制会**丢掉它** —— 两者都只复制内容和权限位，不复制扩展属性。所以**任何不经升级脚本的二进制替换都要重新执行一次 `setcap`**，回滚到旧二进制也一样。

## 告警

支持的事件类型：

| 告警 | 触发条件 |
|---|---|
| **离线** | 节点超过阈值没有上报 |
| **负载** | CPU / 内存 / 磁盘超过规则 |
| **流量** | 周期内用量超过额度 |
| **到期** | 账单到期日临近 |
| **SLA 违约** | 可用性低于设定目标 |
| **流量预测** | 按当前速率预测将在重置前超量 |

通知通道：Telegram、Bark、邮件（SMTP）、Gotify、Server 酱³、Server 酱 Turbo，以及通用 Webhook。通道在插件的通知体系里实现，**插件市场**里可直接安装。

## 维护窗口

计划内维护（重装系统、迁移、带宽调整）期间不希望收到告警时，创建**维护窗口**：在指定时间范围内抑制该节点（或分组）的告警。

窗口结束后告警自动恢复，不需要手工开关。

!!! tip "维护窗口和静音的区别"
    静音是"我现在不想看"，维护窗口是"这段时间的异常是预期的"。后者会记录在案，所以在回顾时能区分"真的没事"和"当时在维护"。
