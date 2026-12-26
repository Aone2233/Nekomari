export type MetricTags = Record<string, string>;

export type MetricTagged = {
  tags?: MetricTags;
};

export type MetricPoint = MetricTagged & {
  time: string;
  value: number | null;
  count?: number;
  labels?: Record<string, string>;
};

export type MetricSeries = MetricTagged & {
	semantics?: string;
	quality?: string;
	window_semantics?: string;
	coverage_start?: string;
	coverage_end_exclusive?: string;
	backing_interval_seconds?: number;
  metric_key: string;
  entity_id: string;
  type?: string;
  unit?: string;
  retention_days?: number;
  downsampled?: boolean;
  downsample_algorithm?: string;
  max_points?: number;
  interval_seconds?: number;
  count: number;
  points: MetricPoint[];
};

export type QueryMetricsResponse = {
  start: string;
  end: string;
  series: MetricSeries[];
  count: number;
  errors?: Record<string, string>;
};

export type PublicPingTask = {
  id: number;
  weight?: number;
  name: string;
  type?: string;
  interval?: number;
  clients?: string[];
  default_on?: boolean;
  /**
   * Nodes the scheduler will skip on this task because their address family cannot
   * reach the target — an IPv6-only node on an IPv4-literal target, say. Computed
   * server-side so the UI and the scheduler cannot disagree; the public nodes API
   * deliberately does not expose node addresses.
   */
  skipped_clients?: string[];
};

export type PingMetricStat = {
  entity_id: string;
  task_id: string;
  /**
   * The address family this statistic was actually measured over ("ipv4"/"ipv6").
   *
   * A hostname is resolved by each node independently, so a dual-stack target can
   * be measured over IPv4 by one node and IPv6 by another. Those are two different
   * paths with different latency and loss, and the backend now reports them as two
   * statistics instead of one mixed number. Empty when the agent did not report a
   * family, which is the pre-change behaviour.
   */
  family?: string;
  protocol?: string;
  role?: string;
  quality?: string;
  semantics?: string;
  percentiles_approximate?: boolean;
  name?: string;
  type?: string;
  interval?: number;
  tags?: MetricTags;
  total: number;
  valid: number;
  loss: number | null;
  valid_known?: boolean;
  loss_approximate?: boolean;
  /** Additive v1.8 multi-probe summary; absent for old Agents. */
  attempts?: number | null;
  success?: number | null;
  /** 每轮等权的平均失败率。 */
  loss_pct?: number | null;
  /** 按总尝试次数加权，计数覆盖整个窗口时才提供。 */
  attempt_loss_pct?: number | null;
  jitter_ms?: number | null;
  min?: number | null;
  max?: number | null;
  avg?: number | null;
  latest?: number | null;
  p50?: number | null;
  p95?: number | null;
  p99?: number | null;
  stddev?: number | null;
  p99_p50_ratio?: number | null;
  window_semantics?: string;
  coverage_start?: string;
  coverage_end_exclusive?: string;
  backing_interval_seconds?: number;
};

export type PingMetricStatsResponse = {
  start: string;
  end: string;
  interval_seconds?: number;
  stats: PingMetricStat[];
  count: number;
};
