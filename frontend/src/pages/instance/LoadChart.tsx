import { memo, type ReactNode, useEffect, useMemo, useRef, useState } from "react";
import { useParams } from "react-router-dom";
import { useTranslation } from "react-i18next";
import { ChartSummary } from "@/components/ChartSummary";
import { LocaleHint } from "@/components/LocaleHint";
import {
  formatTimeShort,
  formatTimeWithSeconds,
} from "@/components/status/slaFormat";
import {
  Card,
  Flex,
  SegmentedControl,
  Select,
  Switch,
  TextField,
} from "@radix-ui/themes";
import {
  DndContext,
  KeyboardSensor,
  MouseSensor,
  TouchSensor,
  closestCenter,
  useSensor,
  useSensors,
  type DragEndEvent,
  type DragOverEvent,
} from "@dnd-kit/core";
import {
  SortableContext,
  arrayMove,
  rectSortingStrategy,
  sortableKeyboardCoordinates,
  useSortable,
} from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import {
  Activity,
  CalendarDays,
  ChartLine,
  Download,
  Eye,
  EyeOff,
  Menu,
  RotateCcw,
  Save,
  Search,
  Trash2,
  X,
} from "lucide-react";
import { CartesianGrid, Line, LineChart, XAxis, YAxis } from "recharts";
import { toast } from "sonner";
import {
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
  type ChartConfig,
} from "@/components/ui/chart";
import { Button } from "@/components/ui/button";
import Loading from "@/components/loading";
import MetricBoundaryAxisTick from "@/components/MetricBoundaryAxisTick";
import PingMetricStatContent from "@/components/PingMetricStatContent";
import Tips from "@/components/ui/tips";
import { useAccount } from "@/contexts/AccountContext";
import { useNodeList } from "@/contexts/NodeListContext";
import { usePublicInfo } from "@/contexts/PublicInfoContext";
import { useRPC2Call } from "@/contexts/RPC2Context";
import { useLocalStorage } from "@/hooks/useLocalStorage";
import { cn } from "@/lib/utils";
import type {
  MetricSeries,
  PingMetricStat,
  PingMetricStatsResponse,
  PublicPingTask,
  QueryMetricsResponse,
} from "@/types/metrics";
import {
  PING_LATENCY_METRIC,
  applyMetricEwma,
  comparePingTaskOrder,
  formatRemainingTags,
  isPingMetric,
  metricChartBoundaryTicks,
  trimMetricChartBoundaryRows,
  metricSeriesColor,
  metricSeriesDataKey,
  metricSeriesKey,
  metricTags,
  metricTagsKey,
  normalizeMetricSeriesList,
  pingMetricStatKey,
  pingSeriesFamily,
  pingTaskId,
  pingTaskName,
  type MetricChartRow,
} from "@/utils/metricSeries";
import { formatBytes } from "@/utils/unitHelper";
import { formatUptime } from "@/utils/timeFormat";
import { metricSeriesToCsv } from "@/utils/metricCsv";
import { downloadRecordCsv, recordCsvUrl } from "@/utils/recordCsv";
import type { RecordFormat } from "@/utils/RecordHelper";

type LoadChartProps = {
  data?: RecordFormat[];
  historyOnly?: boolean;
  onRealtimeActiveChange?: (active: boolean) => void;
};

type ChartSize = "small" | "medium" | "large";
type Aggregation =
  | "avg"
  | "min"
  | "max"
  | "first"
  | "last"
  | "stddev"
  | "p70"
  | "p95"
  | "p99";
type MetricKind =
  | "percent"
  | "bytes"
  | "bytesPerSecond"
  | "count"
  | "temperature"
  | "load"
  | "milliseconds"
  | "seconds"
  | "raw";

type DashboardChart = {
  id: string;
  title: string;
  metrics: string[];
  size: ChartSize;
};

type MetricCatalogItem = {
  key: string;
  label: string;
  kind: MetricKind;
  unit?: string;
  realtimeValue?: (record: RecordFormat, node?: NodeLike) => number | null | undefined;
  realtimeTaggedValues?: (
    record: RecordFormat,
    node?: NodeLike,
  ) => Array<{ tags?: Record<string, string>; value: number | null | undefined }>;
};

type NodeLike = {
  mem_total?: number;
  swap_total?: number;
  disk_total?: number;
};

type MetricDefinition = {
  name: string;
  description?: string;
  type?: string;
  unit?: string;
  retention_days?: number;
};

type RenderSeries = {
  dataKey: string;
  stableKey: string;
  metricKey: string;
  label: string;
  color: string;
  kind: MetricKind;
  pointCount?: number;
  unit?: string;
  yAxisId?: "left" | "right";
  tags?: Record<string, string>;
};

type BuiltChartData = {
  rows: MetricChartRow[];
  series: RenderSeries[];
};

type ChartAxis = {
  id: "left" | "right";
  kind: MetricKind;
  orientation: "left" | "right";
};

type PreparedChartData = BuiltChartData & {
  axes: ChartAxis[];
};

type TimeView = {
  key: string;
  label: string;
  hours?: number;
};

type CustomTimeRange = {
  start: string;
  end: string;
};

type MetricRangeParams =
  | { hours: number }
  | { start: string; end: string };

const MAX_REALTIME_POINTS = 30 * 5;
const HISTORY_MAX_POINTS = 700;
const DASHBOARD_TEMPLATE_KEY = "chartDashboardTemplate";
const CUSTOM_RANGE_DEFAULT_DAYS = 24;
const UPTIME_METRIC = "system.uptime_seconds";

const AGGREGATIONS: Array<{ value: Aggregation; labelKey: string }> = [
  { value: "avg", labelKey: "chart.avg" },
  { value: "min", labelKey: "chart.sampling.min" },
  { value: "max", labelKey: "chart.sampling.max" },
  { value: "first", labelKey: "chart.sampling.first" },
  { value: "last", labelKey: "chart.sampling.last" },
  { value: "stddev", labelKey: "chart.sampling.stddev" },
  { value: "p70", labelKey: "chart.sampling.p70" },
  { value: "p95", labelKey: "chart.sampling.p95" },
  { value: "p99", labelKey: "chart.sampling.p99" },
];

const DEFAULT_DASHBOARD: DashboardChart[] = [
  {
    id: "cpu",
    title: "CPU",
    metrics: ["cpu.usage", "load.average"],
    size: "small",
  },
  {
    id: "memory",
    title: "Memory",
    metrics: ["memory.used", "swap.used"],
    size: "small",
  },
  {
    id: "disk",
    title: "Disk",
    metrics: ["disk.used"],
    size: "small",
  },
  {
    id: "network",
    title: "Network",
    metrics: [
      "net.in.rate",
      "net.out.rate",
      "net.total.down",
      "net.total.up",
    ],
    size: "large",
  },
  {
    id: "ping",
    title: "Latency",
    metrics: [PING_LATENCY_METRIC],
    size: "large",
  },
];

const fallbackCatalog: MetricCatalogItem[] = [
  {
    key: "cpu.usage",
    label: "CPU",
    kind: "percent",
    unit: "%",
    realtimeValue: (record) => record.cpu,
  },
  {
    key: "gpu.usage",
    label: "GPU",
    kind: "percent",
    unit: "%",
    realtimeValue: (record) => record.gpu_usage ?? record.gpu,
  },
  {
    key: "gpu.device.usage",
    label: "GPU Device",
    kind: "percent",
    unit: "%",
    realtimeTaggedValues: (record) =>
      Object.entries(record.gpu_detailed ?? {}).map(([index, gpu]) => ({
        tags: {
          device_index: String(gpu.device_index ?? index),
          device_name: gpu.device_name ?? `GPU ${Number(index) + 1}`,
        },
        value: gpu.usage,
      })),
  },
  {
    key: "gpu.memory.used",
    label: "GPU Memory",
    kind: "bytes",
    unit: "bytes",
    realtimeTaggedValues: (record) =>
      Object.entries(record.gpu_detailed ?? {}).map(([index, gpu]) => ({
        tags: {
          device_index: String(gpu.device_index ?? index),
          device_name: gpu.device_name ?? `GPU ${Number(index) + 1}`,
        },
        value: gpu.mem_used,
      })),
  },
  {
    key: "gpu.memory.total",
    label: "GPU Memory Total",
    kind: "bytes",
    unit: "bytes",
    realtimeTaggedValues: (record) =>
      Object.entries(record.gpu_detailed ?? {}).map(([index, gpu]) => ({
        tags: {
          device_index: String(gpu.device_index ?? index),
          device_name: gpu.device_name ?? `GPU ${Number(index) + 1}`,
        },
        value: gpu.mem_total,
      })),
  },
  {
    key: "gpu.temperature",
    label: "GPU Temperature",
    kind: "temperature",
    unit: "degC",
    realtimeTaggedValues: (record) =>
      Object.entries(record.gpu_detailed ?? {}).map(([index, gpu]) => ({
        tags: {
          device_index: String(gpu.device_index ?? index),
          device_name: gpu.device_name ?? `GPU ${Number(index) + 1}`,
        },
        value: gpu.temperature,
      })),
  },
  {
    key: "memory.used",
    label: "RAM",
    kind: "bytes",
    unit: "bytes",
    realtimeValue: (record) => record.ram,
  },
  {
    key: "memory.total",
    label: "RAM Total",
    kind: "bytes",
    unit: "bytes",
    realtimeValue: (record, node) => record.ram_total || node?.mem_total,
  },
  {
    key: "swap.used",
    label: "Swap",
    kind: "bytes",
    unit: "bytes",
    realtimeValue: (record) => record.swap,
  },
  {
    key: "swap.total",
    label: "Swap Total",
    kind: "bytes",
    unit: "bytes",
    realtimeValue: (record, node) => record.swap_total || node?.swap_total,
  },
  {
    key: "load.average",
    label: "Load",
    kind: "load",
    realtimeValue: (record) => record.load,
  },
  {
    key: "temperature",
    label: "Temperature",
    kind: "temperature",
    unit: "degC",
    realtimeValue: (record) => record.temp,
  },
  {
    key: "disk.used",
    label: "Disk",
    kind: "bytes",
    unit: "bytes",
    realtimeValue: (record) => record.disk,
  },
  {
    key: "disk.total",
    label: "Disk Total",
    kind: "bytes",
    unit: "bytes",
    realtimeValue: (record, node) => record.disk_total || node?.disk_total,
  },
  {
    key: "net.in.rate",
    label: "Download",
    kind: "bytesPerSecond",
    unit: "bytes/s",
    realtimeValue: (record) => record.net_in,
  },
  {
    key: "net.out.rate",
    label: "Upload",
    kind: "bytesPerSecond",
    unit: "bytes/s",
    realtimeValue: (record) => record.net_out,
  },
  {
    key: "net.total.up",
    label: "Total Upload",
    kind: "bytes",
    unit: "bytes",
    realtimeValue: (record) => record.net_total_up,
  },
  {
    key: "net.total.down",
    label: "Total Download",
    kind: "bytes",
    unit: "bytes",
    realtimeValue: (record) => record.net_total_down,
  },
  {
    key: "traffic.up",
    label: "Traffic Upload",
    kind: "bytes",
    unit: "bytes",
  },
  {
    key: "traffic.down",
    label: "Traffic Download",
    kind: "bytes",
    unit: "bytes",
  },
  {
    key: "process.count",
    label: "Processes",
    kind: "count",
    realtimeValue: (record) => record.process,
  },
  {
    key: "connections.tcp",
    label: "TCP",
    kind: "count",
    realtimeValue: (record) => record.connections,
  },
  {
    key: "connections.udp",
    label: "UDP",
    kind: "count",
    realtimeValue: (record) => record.connections_udp,
  },
  {
    key: UPTIME_METRIC,
    label: "Uptime",
    kind: "seconds",
    unit: "s",
    realtimeValue: (record) => record.uptime,
  },
  {
    key: PING_LATENCY_METRIC,
    label: "Ping",
    kind: "milliseconds",
    unit: "ms",
  },
];

const fallbackCatalogMap = new Map(fallbackCatalog.map((item) => [item.key, item]));

const formatTags = (
  metricKey: string,
  tags: Record<string, string> | undefined,
  pingTaskMap: ReadonlyMap<string, PublicPingTask>,
  t: ReturnType<typeof useTranslation>["t"],
) => {
  if (!tags || Object.keys(tags).length === 0) return "";

  const taskId = pingTaskId(tags);
  if (isPingMetric(metricKey) && taskId) {
    const taskLabel = pingTaskName(
      taskId,
      pingTaskMap,
      (id) => `${t("ping.task")} ${id}`,
    );
    const remaining = formatRemainingTags(tags, ["task_id"]);
    return remaining ? `${taskLabel} ${remaining}` : taskLabel;
  }

  if (tags.device_name) {
    const remaining = formatRemainingTags(tags, ["device_name", "device_index"]);
    return remaining ? `${tags.device_name} ${remaining}` : String(tags.device_name);
  }
  if (tags.device_index !== undefined) {
    const deviceLabel = `GPU ${Number(tags.device_index) + 1}`;
    const remaining = formatRemainingTags(tags, ["device_index"]);
    return remaining ? `${deviceLabel} ${remaining}` : deviceLabel;
  }
  if (taskId) {
    const taskLabel = `${t("ping.task")} ${taskId}`;
    const remaining = formatRemainingTags(tags, ["task_id"]);
    return remaining ? `${taskLabel} ${remaining}` : taskLabel;
  }
  return formatRemainingTags(tags);
};

const formatSeriesLabel = (
  metricKey: string,
  tags: Record<string, string> | undefined,
  definitions: Map<string, MetricDefinition>,
  pingTaskMap: ReadonlyMap<string, PublicPingTask>,
  t: ReturnType<typeof useTranslation>["t"],
) => {
  const tagLabel = formatTags(metricKey, tags, pingTaskMap, t);
  if (metricKey === PING_LATENCY_METRIC && tagLabel) return tagLabel;
  const metricLabel = getMetricLabel(metricKey, definitions, t);
  return tagLabel ? `${metricLabel} ${tagLabel}` : metricLabel;
};

const asMetricValue = (value: number | null | undefined) => {
  if (typeof value !== "number" || !Number.isFinite(value)) return null;
  return value;
};

const formatValue = (value: unknown, kind: MetricKind, t: ReturnType<typeof useTranslation>["t"]) => {
  if (typeof value !== "number" || !Number.isFinite(value)) return "-";
  switch (kind) {
    case "percent":
      return `${value.toFixed(2)}%`;
    case "bytes":
      return formatBytes(value);
    case "bytesPerSecond":
      return `${formatBytes(value)}/s`;
    case "count":
      return `${Math.round(value)}`;
    case "temperature":
      return `${value.toFixed(1)}°C`;
    case "milliseconds":
      return `${Math.round(value)} ms`;
    case "seconds":
      return formatUptime(value, t);
    case "load":
      return value.toFixed(2);
    default:
      return Number.isInteger(value) ? String(value) : value.toFixed(2);
  }
};

const getMetricKind = (metricKey: string, unit?: string): MetricKind => {
  const fallback = fallbackCatalogMap.get(metricKey);
  if (fallback) return fallback.kind;
  const normalizedUnit = (unit ?? "").toLowerCase();
  if (normalizedUnit === "%" || normalizedUnit === "percent") return "percent";
  if (normalizedUnit === "bytes") return "bytes";
  if (normalizedUnit === "bytes/s") return "bytesPerSecond";
  if (normalizedUnit === "ms") return "milliseconds";
  if (normalizedUnit.includes("°") || normalizedUnit.includes("deg")) return "temperature";
  if (normalizedUnit === "count") return "count";
  return "raw";
};

const getMetricLabel = (
  metricKey: string,
  definitions: Map<string, MetricDefinition>,
  t: ReturnType<typeof useTranslation>["t"],
) => {
  if (metricKey === UPTIME_METRIC) return t("nodeCard.uptime");
  const fallback = fallbackCatalogMap.get(metricKey);
  if (fallback) return fallback.label;
  const def = definitions.get(metricKey);
  return def?.description || def?.name || metricKey;
};

const chartSizeClass: Record<ChartSize, string> = {
  small: "lg:col-span-1",
  medium: "lg:col-span-2",
  large: "lg:col-span-3",
};

const buildTimeViews = (
  t: ReturnType<typeof useTranslation>["t"],
  maxMetricRetentionDays: number,
): TimeView[] => {
  const views: TimeView[] = [
    { key: "real-time", label: t("common.real_time") },
    { key: "10m", label: t("chart.minutes", { count: 10 }), hours: 10 / 60 },
    { key: "1h", label: t("chart.hours", { count: 1 }), hours: 1 },
  ];
  const validRetentionDays =
    Number.isFinite(maxMetricRetentionDays) && maxMetricRetentionDays > 0
      ? maxMetricRetentionDays
      : 0;

  if (validRetentionDays >= 1) {
    views.push({ key: "1d", label: t("chart.days", { count: 1 }), hours: 24 });
  }
  if (validRetentionDays >= 7) {
    views.push({ key: "7d", label: t("chart.days", { count: 7 }), hours: 7 * 24 });
  }
  if (validRetentionDays > 0 && validRetentionDays !== 1 && validRetentionDays !== 7) {
    const retentionHours = validRetentionDays * 24;
    views.push({
      key: `retention-${retentionHours}`,
      label: Number.isInteger(validRetentionDays)
        ? t("chart.days", { count: validRetentionDays })
        : t("chart.hours", { count: retentionHours }),
      hours: retentionHours,
    });
  }

  views.push({ key: "custom", label: t("chart.customRange") });
  return views;
};

const toChartConfig = (series: RenderSeries[]) => {
  const config: ChartConfig = {};
  for (const item of series) {
    config[item.dataKey] = {
      label: item.label,
      color: item.color,
    };
  }
  return config;
};

const buildRowsFromMetricSeries = (
  metricSeries: MetricSeries[],
  chart: DashboardChart,
  definitions: Map<string, MetricDefinition>,
  pingTaskMap: ReadonlyMap<string, PublicPingTask>,
  t: ReturnType<typeof useTranslation>["t"],
) => {
  const rows = new Map<string, Record<string, string | number | null>>();
  const renderSeries: RenderSeries[] = [];

  metricSeries
    .filter((series) => chart.metrics.includes(series.metric_key))
    .forEach((series, index) => {
      const tags = metricTags(series);
      const stableKey = metricSeriesKey(series.metric_key, tags);
      const dataKey = metricSeriesDataKey(series.metric_key, tags);
      const label = formatSeriesLabel(series.metric_key, tags, definitions, pingTaskMap, t);
      const kind = getMetricKind(series.metric_key, series.unit);
      renderSeries.push({
        dataKey,
        stableKey,
        metricKey: series.metric_key,
        label,
        color: metricSeriesColor(index),
        kind,
        pointCount: (series.points ?? []).reduce(
          (count, point) => count + (typeof point.value === "number" ? 1 : 0),
          0,
        ),
        unit: series.unit,
        tags,
      });

      for (const point of series.points ?? []) {
        const timestamp = new Date(point.time).toISOString();
        const row = rows.get(timestamp) ?? { time: timestamp };
        row[dataKey] = asMetricValue(point.value);
        rows.set(timestamp, row);
      }
    });

  return {
    rows: Array.from(rows.values()).sort(
      (a, b) => new Date(String(a.time)).getTime() - new Date(String(b.time)).getTime(),
    ),
    series: renderSeries,
  };
};

const buildRowsFromRealtime = (
  records: RecordFormat[],
  chart: DashboardChart,
  node: NodeLike | undefined,
  pingTaskMap: ReadonlyMap<string, PublicPingTask>,
  t: ReturnType<typeof useTranslation>["t"],
) => {
  const rows = new Map<string, Record<string, string | number | null>>();
  const renderSeries: RenderSeries[] = [];
  const seriesIndex = new Map<string, RenderSeries>();
  const recent = Array.isArray(records) ? records.slice(-MAX_REALTIME_POINTS) : [];

  for (const record of recent) {
    const time = record.time;
    if (!time) continue;
    const row = rows.get(time) ?? { time };

    for (const metricKey of chart.metrics) {
      const metric = fallbackCatalogMap.get(metricKey);
      if (!metric) continue;

      if (metric.realtimeTaggedValues) {
        const values = metric.realtimeTaggedValues(record, node);
        for (const tagged of values) {
          const key = `${metricKey}:${metricTagsKey(tagged.tags)}`;
          let item = seriesIndex.get(key);
          if (!item) {
            const tagLabel = formatTags(metricKey, tagged.tags, pingTaskMap, t);
            const stableKey = metricSeriesKey(metricKey, tagged.tags);
            item = {
              dataKey: metricSeriesDataKey(metricKey, tagged.tags),
              stableKey,
              metricKey,
              label: tagLabel ? `${metric.label} ${tagLabel}` : metric.label,
              color: metricSeriesColor(renderSeries.length),
              kind: metric.kind,
              unit: metric.unit,
              tags: tagged.tags,
            };
            seriesIndex.set(key, item);
            renderSeries.push(item);
          }
          row[item.dataKey] = asMetricValue(tagged.value);
        }
        continue;
      }

      const key = `${metricKey}:`;
      let item = seriesIndex.get(key);
      if (!item) {
        const stableKey = metricSeriesKey(metricKey);
        item = {
          dataKey: metricSeriesDataKey(metricKey),
          stableKey,
          metricKey,
          label: metric.label,
          color: metricSeriesColor(renderSeries.length),
          kind: metric.kind,
          unit: metric.unit,
        };
        seriesIndex.set(key, item);
        renderSeries.push(item);
      }
      row[item.dataKey] = asMetricValue(metric.realtimeValue?.(record, node));
    }

    rows.set(time, row);
  }

  return {
    rows: Array.from(rows.values()).sort(
      (a, b) => new Date(String(a.time)).getTime() - new Date(String(b.time)).getTime(),
    ),
    series: renderSeries,
  };
};

type SortableChartCardProps = {
  chartId: string;
  children: ReactNode;
  dragLabel: string;
  size: ChartSize;
  title: string;
};

const SortableChartCard = ({
  chartId,
  children,
  dragLabel,
  size,
  title,
}: SortableChartCardProps) => {
  const { attributes, isDragging, listeners, setNodeRef, transform, transition } =
    useSortable({ id: chartId });

  return (
    <div
      ref={setNodeRef}
      style={{ transform: CSS.Transform.toString(transform), transition }}
      className={cn(
        "min-w-0",
        chartSizeClass[size],
        isDragging && "relative z-10 opacity-80",
      )}
      data-chart-card
    >
      <Card className="flex h-full min-w-0 flex-col gap-3">
        {/* On a plain button Orca keeps the arrow keys, which move the chart, for itself. */}
        <div
          role="toolbar"
          aria-label={title}
          className="-mt-2 flex h-5 shrink-0 items-center justify-center"
        >
          <button
            type="button"
            {...attributes}
            {...listeners}
            // dnd-kit would have it read as "sortable", in English in every language.
            aria-roledescription={undefined}
            className="inline-flex h-6 w-10 touch-none cursor-grab items-center justify-center rounded-md text-muted-foreground hover:bg-accent-3 hover:text-accent-12 active:cursor-grabbing"
          >
            <Menu className="size-4" />
            <span className="sr-only">{dragLabel}</span>
          </button>
        </div>
        {children}
      </Card>
    </div>
  );
};

const mergeBuiltChartData = (
  primary: BuiltChartData,
  supplemental: BuiltChartData,
): BuiltChartData => {
  const existingSeries = new Set(primary.series.map((series) => series.stableKey));
  const addedSeries = supplemental.series.filter(
    (series) => !existingSeries.has(series.stableKey),
  );
  if (addedSeries.length === 0) return primary;

  const addedDataKeys = new Set(addedSeries.map((series) => series.dataKey));
  const rows = new Map(primary.rows.map((row) => [String(row.time), { ...row }]));
  for (const row of supplemental.rows) {
    const time = String(row.time);
    const merged = rows.get(time) ?? { time };
    for (const dataKey of addedDataKeys) {
      if (dataKey in row) merged[dataKey] = row[dataKey];
    }
    rows.set(time, merged);
  }

  return {
    rows: Array.from(rows.values()).sort(
      (left, right) =>
        new Date(String(left.time)).getTime() - new Date(String(right.time)).getTime(),
    ),
    series: [...primary.series, ...addedSeries].map((series, index) => ({
      ...series,
      color: metricSeriesColor(index),
    })),
  };
};

const metricUnitKey = (series: RenderSeries) => {
  const unit = series.unit?.trim().toLowerCase();
  return unit ? `unit:${unit}` : `kind:${series.kind}`;
};

const prepareChartData = (
  built: BuiltChartData,
  metricOrder: string[],
  pingTaskMap: ReadonlyMap<string, PublicPingTask>,
): PreparedChartData => {
  const metricPositions = new Map(
    metricOrder.map((metricKey, index) => [metricKey, index]),
  );
  const orderedSeries = [...built.series].sort((left, right) => {
    const positionDelta =
      (metricPositions.get(left.metricKey) ?? Number.MAX_SAFE_INTEGER) -
      (metricPositions.get(right.metricKey) ?? Number.MAX_SAFE_INTEGER);
    if (positionDelta !== 0) return positionDelta;
    if (
      left.metricKey === right.metricKey &&
      isPingMetric(left.metricKey)
    ) {
      const taskOrder = comparePingTaskOrder(left.tags, right.tags, pingTaskMap);
      if (taskOrder !== 0) return taskOrder;
    }
    if (left.stableKey === right.stableKey) return 0;
    return left.stableKey < right.stableKey ? -1 : 1;
  });

  const unitAxes = new Map<string, "left" | "right">();
  const axes: ChartAxis[] = [];
  const series: RenderSeries[] = [];
  for (const item of orderedSeries) {
    const unitKey = metricUnitKey(item);
    let yAxisId = unitAxes.get(unitKey);
    if (!yAxisId) {
      if (unitAxes.size >= 2) continue;
      yAxisId = unitAxes.size === 0 ? "left" : "right";
      unitAxes.set(unitKey, yAxisId);
      axes.push({ id: yAxisId, kind: item.kind, orientation: yAxisId });
    }
    series.push({
      ...item,
      yAxisId,
      color: metricSeriesColor(series.length),
    });
  }

  const plottedDataKeys = new Set(series.map((item) => item.dataKey));
  const rows = built.rows.map((row) => {
    const plottedRow: MetricChartRow = { time: row.time };
    for (const dataKey of plottedDataKeys) {
      if (dataKey in row) plottedRow[dataKey] = row[dataKey];
    }
    return plottedRow;
  });

  return { rows, series, axes };
};

const labelFormatter = (hours: number | undefined) => {
  return (value: any) => {
    const date = new Date(value);
    if (!hours || hours < 24) {
      return formatTimeWithSeconds(date);
    }
    return formatTimeShort(date);
  };
};

const getLatestText = (
  rows: Array<Record<string, string | number | null>>,
  series: RenderSeries[],
  t: ReturnType<typeof useTranslation>["t"],
) => {
  for (let rowIndex = rows.length - 1; rowIndex >= 0; rowIndex--) {
    const row = rows[rowIndex];
    for (let seriesIndex = 0; seriesIndex < series.length; seriesIndex++) {
      const item = series[seriesIndex];
      const value = row[item.dataKey];
      if (typeof value === "number" && Number.isFinite(value)) {
        return `${item.label}: ${formatValue(value, item.kind, t)}`;
      }
    }
  }
  return "-";
};

const normalizeDashboard = (value: unknown): DashboardChart[] => {
  if (!Array.isArray(value)) return DEFAULT_DASHBOARD;
  return value
    .filter((chart): chart is Partial<DashboardChart> => {
      return typeof chart === "object" && chart !== null;
    })
    .map((chart, index) => ({
      id: typeof chart.id === "string" && chart.id ? chart.id : `chart-${index}`,
      title:
        typeof chart.title === "string" && chart.title
          ? chart.title
          : `Chart ${index + 1}`,
      metrics: Array.isArray(chart.metrics)
        ? chart.metrics.filter((metric): metric is string => typeof metric === "string")
        : [],
      size:
        chart.size === "medium" || chart.size === "large" ? chart.size : "small",
    }));
};

const parseDashboardTemplate = (value: unknown): DashboardChart[] => {
  if (Array.isArray(value)) return normalizeDashboard(value);
  if (typeof value !== "string" || value.trim() === "") return DEFAULT_DASHBOARD;
  try {
    const parsed = JSON.parse(value);
    return Array.isArray(parsed) ? normalizeDashboard(parsed) : DEFAULT_DASHBOARD;
  } catch {
    return DEFAULT_DASHBOARD;
  }
};

const toDateTimeLocalValue = (date: Date) => {
  const offset = date.getTimezoneOffset() * 60_000;
  return new Date(date.getTime() - offset).toISOString().slice(0, 16);
};

const buildRecentRange = (days: number): CustomTimeRange => {
  const end = new Date();
  const start = new Date(end.getTime() - days * 24 * 60 * 60 * 1000);
  return {
    start: toDateTimeLocalValue(start),
    end: toDateTimeLocalValue(end),
  };
};

const toQueryRange = (range: CustomTimeRange) => {
  const start = new Date(range.start);
  const end = new Date(range.end);
  if (
    !range.start ||
    !range.end ||
    !Number.isFinite(start.getTime()) ||
    !Number.isFinite(end.getTime()) ||
    end <= start
  ) {
    return null;
  }
  return { start: start.toISOString(), end: end.toISOString() };
};

const LoadChart = ({ data = [], historyOnly = false, onRealtimeActiveChange }: LoadChartProps) => {
  const { t } = useTranslation();
  const { uuid } = useParams<{ uuid: string }>();
  const { call } = useRPC2Call();
  const { account } = useAccount();
  const { publicInfo, refresh: refreshPublicInfo } = usePublicInfo();
  const { nodeList } = useNodeList();
  const node = nodeList?.find((item) => item.uuid === uuid);
  const [definitions, setDefinitions] = useState<MetricDefinition[]>([]);
  const [definitionsLoaded, setDefinitionsLoaded] = useState(false);
  const maxMetricRetentionDays = useMemo(() => {
    if (!definitionsLoaded) return 0;
    const retentionDays = definitions
      .map((definition) => Number(definition.retention_days))
      .filter((days) => Number.isFinite(days) && days > 0);
    if (retentionDays.length > 0) return Math.max(...retentionDays);

    const fallback = Number(publicInfo?.metric_retention_days);
    return Number.isFinite(fallback) && fallback > 0 ? fallback : 0;
  }, [definitions, definitionsLoaded, publicInfo?.metric_retention_days]);
  const timeViews = useMemo(
    () => buildTimeViews(t, maxMetricRetentionDays).filter((view) => !historyOnly || view.key !== "real-time"),
    [t, maxMetricRetentionDays, historyOnly],
  );
  const [viewKey, setViewKey] = useState(historyOnly ? "1h" : "real-time");
  // Keep the selected view valid while rendering: retention can shrink and drop a
  // view (e.g. "7d"), in which case the choice is written back to the first view.
  if (!timeViews.some((view) => view.key === viewKey)) {
    setViewKey(timeViews[0].key);
  }
  const selectedView = timeViews.find((view) => view.key === viewKey) ?? timeViews[0];
  const isRealtime = selectedView.key === "real-time";
  const isCustomRange = selectedView.key === "custom";
  const [customDraftRange, setCustomDraftRange] = useState<CustomTimeRange>(() =>
    buildRecentRange(CUSTOM_RANGE_DEFAULT_DAYS),
  );
  const [customQueryRange, setCustomQueryRange] = useState<CustomTimeRange>(() =>
    buildRecentRange(CUSTOM_RANGE_DEFAULT_DAYS),
  );
  const [customQueryRevision, setCustomQueryRevision] = useState(0);
  const [customRangeError, setCustomRangeError] = useState<string | null>(null);
  const [aggregation, setAggregation] = useLocalStorage<Aggregation>(
    "komari-instance-metric-aggregation",
    "avg",
  );
  const [ewmaEnabled, setEwmaEnabled] = useLocalStorage(
    "komari-instance-metric-ewma",
    false,
  );
  const [hiddenSeries, setHiddenSeries] = useLocalStorage<Record<string, boolean>>(
    "komari-instance-metric-hidden-series",
    {},
  );
  // The admin history view belongs to the panel, not to the installed public theme.
  const globalDashboardTemplate = historyOnly ? undefined : publicInfo?.theme_settings?.[DASHBOARD_TEMPLATE_KEY];
  const [dashboard, setDashboard] = useState<DashboardChart[]>(() =>
    parseDashboardTemplate(globalDashboardTemplate),
  );
  const [previousGlobalDashboardTemplate, setPreviousGlobalDashboardTemplate] =
    useState(globalDashboardTemplate);
  // Re-seed the locally edited dashboard while rendering when the global template
  // changes, so no effect has to write state synchronously.
  if (globalDashboardTemplate !== previousGlobalDashboardTemplate) {
    setPreviousGlobalDashboardTemplate(globalDashboardTemplate);
    setDashboard(parseDashboardTemplate(globalDashboardTemplate));
  }
  const charts = useMemo(() => normalizeDashboard(dashboard), [dashboard]);
  const [savingGlobalTemplate, setSavingGlobalTemplate] = useState(false);
  const [pingTasks, setPingTasks] = useState<PublicPingTask[]>([]);
  const [pingStats, setPingStats] = useState<PingMetricStat[]>([]);
  const [metricSeries, setMetricSeries] = useState<MetricSeries[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // What the status region says. Nothing until the user changes something, or it would talk
  // over a page that is just being read; without a text it follows the request.
  const [notice, setNotice] = useState<{ text?: string } | null>(null);
  const addChartRef = useRef<HTMLButtonElement>(null);
  const [previousMetricRequestKey, setPreviousMetricRequestKey] = useState("");
  const [previousPingStatsRequestKey, setPreviousPingStatsRequestKey] = useState("");
  const chartSensors = useSensors(
    useSensor(MouseSensor, { activationConstraint: { distance: 6 } }),
    useSensor(TouchSensor, {
      activationConstraint: { delay: 180, tolerance: 6 },
    }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  );

  useEffect(() => {
    onRealtimeActiveChange?.(isRealtime);
  }, [isRealtime, onRealtimeActiveChange]);

  useEffect(() => {
    let active = true;
    call<unknown, MetricDefinition[]>("public:listMetricDefinitions")
      .then((items) => {
        if (active) {
          setDefinitions(Array.isArray(items) ? items : []);
          setDefinitionsLoaded(true);
        }
      })
      .catch(() => {
        if (active) {
          setDefinitions([]);
          setDefinitionsLoaded(true);
        }
      });
    return () => {
      active = false;
    };
  }, [call]);

  useEffect(() => {
    let active = true;
    call<unknown, PublicPingTask[]>("public:getPublicPingTasks")
      .then((items) => {
        if (active) setPingTasks(Array.isArray(items) ? items : []);
      })
      .catch(() => {
        if (active) setPingTasks([]);
      });
    return () => {
      active = false;
    };
  }, [call]);

  const definitionMap = useMemo(
    () => new Map(definitions.map((item) => [item.name, item])),
    [definitions],
  );
  const pingTaskMap = useMemo(
    () => new Map(pingTasks.map((item) => [String(item.id), item])),
    [pingTasks],
  );

  const metricOptions = useMemo(() => {
    const merged = new Map<string, MetricCatalogItem>();
    for (const item of fallbackCatalog) {
      // Do not offer the new metric on an older or unreachable backend: one
      // unknown key would fail the entire historical query.
      if (item.key === UPTIME_METRIC && !definitions.some((def) => def.name === item.key)) continue;
      merged.set(item.key, item.key === UPTIME_METRIC ? { ...item, label: t("nodeCard.uptime") } : item);
    }
    for (const def of definitions) {
      if (!merged.has(def.name)) {
        merged.set(def.name, {
          key: def.name,
          label: def.description || def.name,
          kind: getMetricKind(def.name, def.unit),
          unit: def.unit,
        });
      }
    }
    return Array.from(merged.values()).sort((a, b) => a.label.localeCompare(b.label));
  }, [definitions, t]);

  const customQuery = useMemo(
    () => toQueryRange(customQueryRange),
    [customQueryRange],
  );
  const queryHours = isRealtime ? 1 : selectedView.hours;
  const queryRange = isCustomRange ? customQuery : null;
  const queryStart = queryRange?.start;
  const queryEnd = queryRange?.end;
  const queryRangeSignature =
    queryStart && queryEnd
      ? `${queryStart}|${queryEnd}|${customQueryRevision}`
      : "";
  const displayRangeHours =
    queryStart && queryEnd
      ? (new Date(queryEnd).getTime() - new Date(queryStart).getTime()) / 3_600_000
      : selectedView.hours;
  const metricRangeParams = useMemo<MetricRangeParams>(
    () =>
      queryRangeSignature
        ? { start: queryStart!, end: queryEnd! }
        : { hours: queryHours ?? 1 },
    [queryEnd, queryHours, queryRangeSignature, queryStart],
  );
  const uptimeAvailable = charts.some((chart) => chart.metrics.includes(UPTIME_METRIC)) && definitionMap.has(UPTIME_METRIC);
  const metricKeys = useMemo(() => {
    const keys = charts.flatMap((chart) =>
      chart.metrics.filter((metricKey) => {
        if (metricKey === UPTIME_METRIC && !uptimeAvailable) return false;
        if (!isRealtime) return true;
        const metric = fallbackCatalogMap.get(metricKey);
        return !metric?.realtimeValue && !metric?.realtimeTaggedValues;
      }),
    );
    return Array.from(new Set(keys)).sort();
  }, [charts, isRealtime, uptimeAvailable]);

  // 必须与 metricRangeParams 的 useMemo 依赖完全一致：它依赖 queryRangeSignature
  // （= start|end|customQueryRevision），而 customQueryRevision 会在重新应用同一区间时
  // 自增。若只取 start|end，就会出现“依赖变了、触发重取，但守卫不触发、不重置”的错配。
  const rangeSignature = queryRangeSignature || `h${queryHours ?? 1}`;
  const metricRequestKey = uuid && metricKeys.length > 0
    ? `${uuid}|${metricKeys.join(",")}|${rangeSignature}|${aggregation}`
    : "";
  const pingStatsRequestKey = uuid && metricKeys.some(isPingMetric)
    ? `${uuid}|${metricKeys.join(",")}|${rangeSignature}`
    : "";
  // Reset the request-scoped data while rendering when the request changes, so the
  // fetch effects below never have to write state synchronously.
  if (previousMetricRequestKey !== metricRequestKey) {
    setPreviousMetricRequestKey(metricRequestKey);
    setMetricSeries([]);
    setLoading(metricRequestKey !== "");
    setError(null);
  }
  if (previousPingStatsRequestKey !== pingStatsRequestKey) {
    setPreviousPingStatsRequestKey(pingStatsRequestKey);
    setPingStats([]);
  }

  useEffect(() => {
    if (!uuid || metricKeys.length === 0) {
      return;
    }

    let active = true;

    call<any, QueryMetricsResponse>(
      "public:queryMetrics",
      {
        metric_keys: metricKeys,
        entity_id: uuid,
        ...metricRangeParams,
        max_points: HISTORY_MAX_POINTS,
        aggregation,
        aggregation_by_metric: { [UPTIME_METRIC]: "last" },
        fill_empty: true,
      },
      { timeout: 30000 },
    )
      .then((result) => {
        if (!active) return;
        setMetricSeries(normalizeMetricSeriesList(result?.series));
        setLoading(false);
      })
      .catch((err) => {
        if (!active) return;
        setError(err?.message || "Error");
        setLoading(false);
      });

    return () => {
      active = false;
    };
  }, [
    aggregation,
    call,
    metricKeys,
    metricRangeParams,
    uuid,
  ]);

  useEffect(() => {
    if (!uuid || !metricKeys.some(isPingMetric)) {
      return;
    }

    let active = true;
    call<any, PingMetricStatsResponse>(
      "public:getPingMetricStats",
      {
        entity_id: uuid,
        ...metricRangeParams,
        max_points: HISTORY_MAX_POINTS,
      },
      { timeout: 30000 },
    )
      .then((result) => {
        if (!active) return;
        setPingStats(Array.isArray(result?.stats) ? result.stats : []);
      })
      .catch(() => {
        if (active) setPingStats([]);
      });

    return () => {
      active = false;
    };
  }, [
    call,
    metricKeys,
    metricRangeParams,
    uuid,
  ]);

  const pingStatsMap = useMemo(
    () => new Map(pingStats.map((stat) => [pingMetricStatKey(stat.entity_id, stat.task_id, stat.family, stat.protocol ?? stat.tags?.protocol, stat.role ?? stat.tags?.role), stat])),
    [pingStats],
  );

  const hiddenKey = (chartId: string, series: RenderSeries) =>
    `${chartId}:${series.stableKey}`;

  const isSeriesHidden = (chartId: string, series: RenderSeries) =>
    hiddenSeries[hiddenKey(chartId, series)] === true;

  const toggleSeries = (chartId: string, series: RenderSeries) => {
    const key = hiddenKey(chartId, series);
    setHiddenSeries((current) => ({
      ...current,
      [key]: !current[key],
    }));
  };

  const toggleAllSeries = (chartId: string, series: RenderSeries[]) => {
    const allHidden = series.length > 0 && series.every((item) => isSeriesHidden(chartId, item));
    setHiddenSeries((current) => {
      const next = { ...current };
      for (const item of series) {
        next[hiddenKey(chartId, item)] = !allHidden;
      }
      return next;
    });
  };

  const updateChart = (id: string, updater: (chart: DashboardChart) => DashboardChart) => {
    setDashboard((current) => normalizeDashboard(current).map((chart) => (chart.id === id ? updater(chart) : chart)));
  };

  const addChart = (metricKey: string) => {
    if (!metricKey) return;
    const title = getMetricLabel(metricKey, definitionMap, t);
    setNotice({ text: `${t("nodeCard.chart")} ${title}: ${t("common.added_successfully")}` });
    setDashboard((current) => {
      const normalized = normalizeDashboard(current);
      const nextIndex = normalized.length + 1;
      return [
        ...normalized,
        {
          id: `custom-${Date.now()}`,
          title: title || `Chart ${nextIndex}`,
          metrics: [metricKey],
          size: "medium",
        },
      ];
    });
  };

  // A button that is removed with its chart or metric takes the focus with it, and the next
  // Tab starts at the top of the page again. So focus moves on before the removal.
  const removeChart = (chart: DashboardChart, button: HTMLElement) => {
    const card = button.closest("[data-chart-card]");
    const neighbour = card?.nextElementSibling ?? card?.previousElementSibling;
    (neighbour?.querySelector<HTMLElement>("[data-remove-chart]") ?? addChartRef.current)?.focus();
    setNotice({
      text: `${t("nodeCard.chart")} ${chart.title}: ${t("common.deleted_successfully")}`,
    });
    setDashboard((current) => normalizeDashboard(current).filter((item) => item.id !== chart.id));
  };

  const resetDashboard = () => {
    setNotice({ text: `${t("chart.dashboard")}: ${t("common.reset")}` });
    setDashboard(parseDashboardTemplate(globalDashboardTemplate));
  };

  const selectRecentRange = (days: number) => {
    setCustomDraftRange(buildRecentRange(days));
    setCustomRangeError(null);
  };

  const applyCustomRange = () => {
    if (!toQueryRange(customDraftRange)) {
      setCustomRangeError(t("chart.invalidTimeRange"));
      return;
    }
    setCustomQueryRange(customDraftRange);
    setCustomQueryRevision((current) => current + 1);
    setCustomRangeError(null);
    setNotice({});
  };

  const saveGlobalTemplate = async () => {
    const theme = publicInfo?.theme;
    if (!theme) return;

    setSavingGlobalTemplate(true);
    try {
      const existingSettings =
        publicInfo.theme_settings &&
        typeof publicInfo.theme_settings === "object" &&
        !Array.isArray(publicInfo.theme_settings)
          ? publicInfo.theme_settings
          : {};
      const response = await fetch(
        `/api/admin/theme/settings?theme=${encodeURIComponent(theme)}`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            ...existingSettings,
            [DASHBOARD_TEMPLATE_KEY]: JSON.stringify(charts, null, 2),
          }),
        },
      );
      if (!response.ok) {
        const result = await response.json().catch(() => null);
        throw new Error(result?.message || `HTTP ${response.status}`);
      }
      toast.success(t("chart.globalTemplateSaved"));
      refreshPublicInfo();
    } catch (saveError) {
      const message =
        saveError instanceof Error ? saveError.message : String(saveError);
      toast.error(`${t("chart.globalTemplateSaveFailed")}: ${message}`);
    } finally {
      setSavingGlobalTemplate(false);
    }
  };

  const exportMetricCsv = () => {
    if (!uuid || metricSeries.length === 0) return;
    let csv: string;
    try {
      csv = metricSeriesToCsv(metricSeries);
    } catch {
      toast.error(t("chart.exportFailed"));
      return;
    }
    const date = new Date().toISOString().slice(0, 10);
    const filename = `nekomari-${uuid}-${selectedView.key}-${date}.csv`;
    const blob = new Blob([csv], { type: "text/csv;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = filename;
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 0);
  };

  const exportRecordsCsv = async () => {
    if (!uuid) return;
    if (isCustomRange && !queryRange) return;
    const range = isCustomRange && queryRange ? queryRange : { hours: displayRangeHours ?? 1 };
    try {
      await downloadRecordCsv(recordCsvUrl("load", uuid, range), "nekomari-load-buckets.csv");
    } catch (error) {
      toast.error(t(error instanceof Error && error.message === "csv_too_large"
        ? "chart.exportRecordsTooLarge" : "chart.exportRecordsFailed"));
    }
  };

  const addMetric = (chart: DashboardChart, metricKey: string) => {
    if (!metricKey || chart.metrics.includes(metricKey)) return;
    const label = getMetricLabel(metricKey, definitionMap, t);
    setNotice({ text: `${chart.title}, ${label}: ${t("common.added_successfully")}` });
    updateChart(chart.id, (current) =>
      current.metrics.includes(metricKey)
        ? current
        : { ...current, metrics: [...current.metrics, metricKey] },
    );
  };

  const removeMetric = (chart: DashboardChart, metricKey: string, button: HTMLElement) => {
    // Not to the next metric: a removal requests the data again, which redraws all of them.
    button
      .closest("[data-chart-card]")
      ?.querySelector<HTMLElement>("[data-add-metric]")
      ?.focus();
    const label = getMetricLabel(metricKey, definitionMap, t);
    setNotice({ text: `${chart.title}, ${label}: ${t("common.deleted_successfully")}` });
    updateChart(chart.id, (current) => ({
      ...current,
      metrics: current.metrics.filter((item) => item !== metricKey),
    }));
  };

  const setChartSize = (chartId: string, size: ChartSize) => {
    updateChart(chartId, (chart) => ({ ...chart, size }));
  };

  const handleChartDragEnd = ({ active, over }: DragEndEvent) => {
    if (!over || active.id === over.id) return;
    setDashboard((current) => {
      const normalized = normalizeDashboard(current);
      const oldIndex = normalized.findIndex((chart) => chart.id === active.id);
      const newIndex = normalized.findIndex((chart) => chart.id === over.id);
      if (oldIndex < 0 || newIndex < 0) return current;
      return arrayMove(normalized, oldIndex, newIndex);
    });
  };
  const customInputMax = toDateTimeLocalValue(new Date());
  const statusText = !notice
    ? ""
    : (notice.text ??
      (loading ? t("loading") : error ? "" : `${t("chart.dashboard")}: ${selectedView.label}`));
  const describeDrag =
    (key: "dragOver" | "dragEnd" | "dragCancel") =>
    ({ active, over }: Pick<DragOverEvent, "active"> & Partial<DragOverEvent>) => {
      const position = (id: unknown) => charts.findIndex((chart) => chart.id === id);
      return t(`chart.${key}`, {
        title: charts[position(active.id)]?.title,
        position: position(over?.id ?? active.id) + 1,
        total: charts.length,
      });
    };

  return (
    <Flex direction="column" align="center" gap="4" className="km-load-chart w-full max-w-screen">
      <div role="status" aria-atomic="false" className="sr-only">
        {statusText}
      </div>
      <div className="w-full overflow-x-auto px-2">
        <div className="w-max mx-auto">
          <SegmentedControl.Root
            aria-label={t("uptimeHistory.range")}
            value={selectedView.key}
            onValueChange={(value) => {
              setViewKey(value);
              setNotice({});
            }}
          >
            {timeViews.map((view) => (
              <SegmentedControl.Item key={view.key} value={view.key} className="capitalize">
                {view.label}
              </SegmentedControl.Item>
            ))}
          </SegmentedControl.Root>
        </div>
      </div>

      {isCustomRange && (
        <div className="w-full max-w-[1100px] px-2" role="group" aria-label={t("chart.customRange")}>
          <div className="flex flex-col gap-3 border-y border-accent-5 py-3 sm:flex-row sm:flex-wrap sm:items-end">
            <div className="flex items-center gap-2 text-sm font-medium sm:self-center">
              <CalendarDays className="size-4 text-muted-foreground" />
              <span>{t("chart.customRange")}</span>
            </div>
            <label className="flex min-w-0 flex-1 flex-col gap-1 text-xs text-muted-foreground sm:min-w-56">
              <span>{t("chart.startTime")}</span>
              <TextField.Root
                type="datetime-local"
                value={customDraftRange.start}
                max={customInputMax}
                onChange={(event) => {
                  setCustomDraftRange((current) => ({
                    ...current,
                    start: event.target.value,
                  }));
                  setCustomRangeError(null);
                }}
                aria-label={t("chart.startTime")}
                aria-invalid={customRangeError !== null}
              />
            </label>
            <span className="hidden pb-2 text-muted-foreground sm:block">-</span>
            <label className="flex min-w-0 flex-1 flex-col gap-1 text-xs text-muted-foreground sm:min-w-56">
              <span>{t("chart.endTime")}</span>
              <TextField.Root
                type="datetime-local"
                value={customDraftRange.end}
                max={customInputMax}
                onChange={(event) => {
                  setCustomDraftRange((current) => ({
                    ...current,
                    end: event.target.value,
                  }));
                  setCustomRangeError(null);
                }}
                aria-label={t("chart.endTime")}
                aria-invalid={customRangeError !== null}
              />
            </label>
            <Select.Root
              value=""
              onValueChange={(value) => selectRecentRange(Number(value))}
            >
              <Select.Trigger
                placeholder={t("chart.quickRange")}
                aria-label={t("chart.quickRange")}
              />
              <Select.Content>
                <Select.Item value="1">{t("chart.recentDay")}</Select.Item>
                <Select.Item value="7">{t("chart.recentWeek")}</Select.Item>
                <Select.Item value="15">
                  {t("chart.recentDays", { count: 15 })}
                </Select.Item>
                <Select.Item value="30">
                  {t("chart.recentDays", { count: 30 })}
                </Select.Item>
              </Select.Content>
            </Select.Root>
            <Button type="button" size="sm" onClick={applyCustomRange}>
              <Search className="size-4" />
              {t("chart.query")}
            </Button>
          </div>
          {customRangeError && (
            <div role="alert" className="pt-2 text-sm text-red-500">{customRangeError}</div>
          )}
        </div>
      )}

      <Card className="km-load-chart-controls w-full max-w-[1100px]">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-3">
            <div className="flex items-center gap-2 text-sm font-medium">
              <Activity className="size-4 text-muted-foreground" />
              <span>{t("chart.dashboard", "Charts")}</span>
            </div>
            <div className="flex items-center gap-2 text-sm">
              <div className="flex items-center gap-1">
                <span>{t("chart.samplingAlgorithm", "Sampling algorithm")}</span>
                <Tips
                  mode="popup"
                  side="top"
                  ariaLabel={`${t("common.help")}: ${t("chart.samplingAlgorithm", "Sampling algorithm")}`}
                >
                  <LocaleHint
                    className="block max-w-72"
                    text={t("chart.samplingAlgorithmTips")}
                  />
                </Tips>
              </div>
              <Select.Root
                value={aggregation}
                onValueChange={(value) => {
                  setAggregation(value as Aggregation);
                  setNotice({});
                }}
              >
                <Select.Trigger aria-label={t("chart.samplingAlgorithm", "Sampling algorithm")} />
                <Select.Content>
                  {AGGREGATIONS.map((item) => (
                    <Select.Item key={item.value} value={item.value}>
                      {t(item.labelKey)}
                    </Select.Item>
                  ))}
                </Select.Content>
              </Select.Root>
            </div>
            <div className="flex items-center gap-2 text-sm">
              <label className="flex items-center gap-2">
                <Switch checked={ewmaEnabled} onCheckedChange={setEwmaEnabled} />
                <span>EWMA</span>
              </label>
              <Tips mode="popup" side="top" ariaLabel={`${t("common.help")}: EWMA`}>
                <LocaleHint text={t("chart.cutPeak_tips")} />
              </Tips>
            </div>
          </div>
          <div className="flex max-w-full flex-wrap items-center justify-end gap-2">
            {!historyOnly && account?.logged_in && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={saveGlobalTemplate}
                disabled={savingGlobalTemplate}
              >
                <Save className="size-4" />
                {t("chart.saveGlobalTemplate")}
              </Button>
            )}
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={exportMetricCsv}
              disabled={loading || metricSeries.length === 0}
            >
              <Download className="size-4" />
              {t("chart.exportCsv")}
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={exportRecordsCsv}
              disabled={!uuid || (isCustomRange && !queryRange)}
              title={t("chart.exportBucketsHelp")}
            >
              <Download className="size-4" />
              {t("chart.exportRecordsCsv")}
            </Button>
            <Button type="button" variant="outline" size="sm" onClick={resetDashboard}>
              <RotateCcw className="size-4" />
              {t("common.reset", "Reset")}
            </Button>
            <Select.Root value="" onValueChange={addChart}>
              <Select.Trigger
                ref={addChartRef}
                placeholder={t("chart.addChart", "Add chart")}
                aria-label={t("chart.addChart", "Add chart")}
              />
              <Select.Content>
                {metricOptions.map((item) => (
                  <Select.Item key={item.key} value={item.key}>
                    {item.label}
                  </Select.Item>
                ))}
              </Select.Content>
            </Select.Root>
          </div>
        </div>
      </Card>

      {loading && (
        <div className="w-full text-center">
          <Loading />
        </div>
      )}
      {error && <div role="alert" className="w-full text-center text-red-500">{error}</div>}

      <DndContext
        sensors={chartSensors}
        collisionDetection={closestCenter}
        onDragEnd={handleChartDragEnd}
        accessibility={{
          screenReaderInstructions: { draggable: t("chart.dragInstructions") },
          announcements: {
            // Followed at once by the first onDragOver, which says where the chart is.
            onDragStart: () => undefined,
            onDragOver: describeDrag("dragOver"),
            onDragEnd: describeDrag("dragEnd"),
            onDragCancel: describeDrag("dragCancel"),
          },
        }}
      >
        <SortableContext
          items={charts.map((chart) => chart.id)}
          strategy={rectSortingStrategy}
        >
          <div className="km-load-chart-canvas grid w-full max-w-[1100px] grid-cols-1 gap-3 lg:grid-cols-3">
            {charts.map((chart) => {
          const chartPingStatsMap = pingStatsMap;
          const metricBuilt = buildRowsFromMetricSeries(
            metricSeries,
            chart,
            definitionMap,
            pingTaskMap,
            t,
          );
          const rawBuilt = isRealtime
            ? mergeBuiltChartData(
                buildRowsFromRealtime(data, chart, node, pingTaskMap, t),
                metricBuilt,
              )
            : metricBuilt;
          const built = prepareChartData(rawBuilt, chart.metrics, pingTaskMap);
          const chartRows = trimMetricChartBoundaryRows(
            applyMetricEwma(built.rows, built.series.filter((item) => item.metricKey !== UPTIME_METRIC), ewmaEnabled),
            built.series.map((item) => item.dataKey),
          );
          const chartTicks = metricChartBoundaryTicks(chartRows);
          const visibleSeries = built.series.filter((item) => !isSeriesHidden(chart.id, item));
          const chartConfig = toChartConfig(visibleSeries);
          const latestText = getLatestText(chartRows, built.series, t);
          const allHidden = built.series.length > 0 && visibleSeries.length === 0;
          // Every card has the same buttons, so their names say which chart they act on.
          const named = (action: string) => `${action}: ${chart.title}`;
          const removeLabel = named(t("common.delete", "Delete"));
          const toggleAllLabel = named(allHidden ? t("chart.showAll") : t("chart.hideAll"));
          const removeMetricLabel = (metricKey: string) =>
            `${t("chart.removeMetric", "Remove metric")}: ${getMetricLabel(metricKey, definitionMap, t)}`;

          return (
            <SortableChartCard
              key={chart.id}
              chartId={chart.id}
              size={chart.size}
              title={chart.title}
              dragLabel={named(t("chart.move"))}
            >
              <div className="flex min-w-0 items-start justify-between gap-2">
                <div className="min-w-0">
                  <div className="flex items-center gap-2">
                    <ChartLine className="size-4 shrink-0 text-muted-foreground" />
                    <h2 className="truncate text-lg font-bold">{chart.title}</h2>
                  </div>
                  <div className="mt-1 truncate text-xs text-muted-foreground">
                    {latestText}
                  </div>
                </div>
                <div className="flex shrink-0 items-center gap-1">
                  <SegmentedControl.Root
                    size="1"
                    aria-label={named(t("chart.size"))}
                    value={chart.size}
                    onValueChange={(value) => setChartSize(chart.id, value as ChartSize)}
                  >
                    <SegmentedControl.Item value="small">S</SegmentedControl.Item>
                    <SegmentedControl.Item value="medium">M</SegmentedControl.Item>
                    <SegmentedControl.Item value="large">L</SegmentedControl.Item>
                  </SegmentedControl.Root>
                  <button
                    type="button"
                    title={removeLabel}
                    aria-label={removeLabel}
                    data-remove-chart
                    onClick={(event) => removeChart(chart, event.currentTarget)}
                    className="inline-flex size-8 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent-4 hover:text-accent-12"
                  >
                    <Trash2 className="size-4" />
                  </button>
                </div>
              </div>

              <div className="flex flex-wrap items-center gap-2">
                {built.series.length > 0 && (
                  <button
                    type="button"
                    title={toggleAllLabel}
                    aria-label={toggleAllLabel}
                    onClick={() => toggleAllSeries(chart.id, built.series)}
                    className="inline-flex size-7 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent-4 hover:text-accent-12"
                  >
                    {allHidden ? <Eye className="size-4" /> : <EyeOff className="size-4" />}
                  </button>
                )}
                {built.series.length > 0
                  ? built.series.map((item) => {
                      const hidden = isSeriesHidden(chart.id, item);
                      const taskId = pingTaskId(item.tags);
                      const stat =
                        isPingMetric(item.metricKey) && uuid && taskId
                          ? chartPingStatsMap?.get(
                              pingMetricStatKey(
                                uuid,
                                taskId,
                                pingSeriesFamily(item.tags),
                                item.tags?.protocol,
                                item.tags?.role,
                              ),
                            )
                          : undefined;
                      return (
                        <div
                          key={item.stableKey}
                          className={cn(
                            "inline-flex max-w-full items-center overflow-hidden rounded-md text-xs transition-colors",
                            hidden
                              ? "bg-accent-2 text-muted-foreground"
                              : "bg-accent-3 text-accent-12",
                          )}
                        >
                          <button
                            type="button"
                            aria-pressed={!hidden}
                            onClick={() => toggleSeries(chart.id, item)}
                            className="inline-flex min-w-0 items-center gap-1 px-2 py-1"
                          >
                            <span
                              className="size-2 shrink-0 rounded-[2px]"
                              style={{ backgroundColor: hidden ? "var(--gray-8)" : item.color }}
                            />
                            <span className={cn("truncate", hidden && "line-through")}>
                              {item.label}
                            </span>
                          </button>
                          {stat && (
                            <Tips
                              mode="auto"
                              side="top"
                              className="shrink-0"
                              ariaLabel={`${item.label} ${t("common.details")}`}
                            >
                              <PingMetricStatContent stat={stat} t={t} />
                            </Tips>
                          )}
                          <button
                            type="button"
                            title={removeMetricLabel(item.metricKey)}
                            aria-label={removeMetricLabel(item.metricKey)}
                            onClick={(event) => removeMetric(chart, item.metricKey, event.currentTarget)}
                            className="self-stretch px-1.5 text-muted-foreground hover:bg-accent-4 hover:text-accent-12"
                          >
                            <X className="size-3" />
                          </button>
                        </div>
                      );
                    })
                  : chart.metrics.map((metricKey, index) => (
                      <span
                        key={metricKey}
                        className="inline-flex max-w-full items-center gap-1 rounded-md bg-accent-3 px-2 py-1 text-xs"
                      >
                        <span
                          className="size-2 shrink-0 rounded-[2px]"
                          style={{ backgroundColor: metricSeriesColor(index) }}
                        />
                        <span className="truncate">{getMetricLabel(metricKey, definitionMap, t)}</span>
                        <button
                          type="button"
                          title={removeMetricLabel(metricKey)}
                          aria-label={removeMetricLabel(metricKey)}
                          onClick={(event) => removeMetric(chart, metricKey, event.currentTarget)}
                          className="rounded-sm text-muted-foreground hover:text-accent-12"
                        >
                          <X className="size-3" />
                        </button>
                      </span>
                    ))}
                <Select.Root value="" onValueChange={(value) => addMetric(chart, value)}>
                  <Select.Trigger
                    placeholder="+"
                    aria-label={named(t("chart.addMetric", "Add metric"))}
                    data-add-metric
                    className="h-7 w-8"
                  />
                  <Select.Content>
                    {metricOptions.map((item) => (
                      <Select.Item key={item.key} value={item.key}>
                        {item.label}
                      </Select.Item>
                    ))}
                  </Select.Content>
                </Select.Root>
              </div>

              {chart.metrics.includes(UPTIME_METRIC) && (
                <p className="text-xs text-muted-foreground" data-testid="uptime-history-note">
                  {t("chart.uptimeHistoryNote")}
                </p>
              )}

              {chartRows.length === 0 || built.series.length === 0 ? (
                <div className="flex h-44 items-center justify-center text-sm text-muted-foreground">
                  {t("dashboard.noData")}
                </div>
              ) : (
                <>
                <ChartContainer
                  config={chartConfig}
                  className="min-h-[220px] w-full"
                  aria-label={chart.title}
                >
                  <LineChart
                    data={chartRows}
                    accessibilityLayer
                    margin={{ top: 16, right: 8, bottom: 4, left: 8 }}
                  >
                    {/* v3 grid lines follow the axis named here; "left" is always the first unit axis. */}
                    <CartesianGrid vertical={false} yAxisId="left" />
                    <XAxis
                      dataKey="time"
                      tickLine={false}
                      axisLine={false}
                      ticks={chartTicks}
                      tick={<MetricBoundaryAxisTick boundaries={chartTicks} />}
                      interval={0}
                      height={32}
                      allowDuplicatedCategory={false}
                    />
                    {built.axes.map((axis) => (
                      <YAxis
                        key={axis.id}
                        yAxisId={axis.id}
                        tickLine={false}
                        axisLine={false}
                        domain={axis.kind === "percent" ? [0, 100] : undefined}
                        tickFormatter={(value) =>
                          formatValue(Number(value), axis.kind, t).replace(
                            / /g,
                            "\u00a0",
                          )
                        }
                        orientation={axis.orientation}
                        type="number"
                        width={1}
                        mirror
                        tick={{ dx: axis.orientation === "left" ? 8 : -8 }}
                      />
                    ))}
                    <ChartTooltip
                      cursor={false}
                      formatter={(value, name) => {
                        const item = built.series.find((series) => series.dataKey === name);
                        return formatValue(value, item?.kind ?? "raw", t);
                      }}
                      content={
                        <ChartTooltipContent
                          labelFormatter={labelFormatter(displayRangeHours)}
                          indicator="dot"
                        />
                      }
                    />
                    {built.series.map((item) => (
                      <Line
                        key={item.dataKey}
                        dataKey={item.dataKey}
                        name={item.dataKey}
                        yAxisId={item.yAxisId}
                        stroke={item.color}
                        dot={item.pointCount !== undefined && item.pointCount <= 30}
                        isAnimationActive={false}
                        strokeWidth={2}
                        connectNulls={false}
                        type={item.metricKey === UPTIME_METRIC ? "stepAfter" : "linear"}
                        hide={isSeriesHidden(chart.id, item)}
                      />
                    ))}
                  </LineChart>
                </ChartContainer>
                <ChartSummary
                  title={chart.title}
                  rows={chartRows}
                  series={visibleSeries.map((item) => ({
                    key: item.dataKey,
                    label: item.label,
                    format: (value) => formatValue(value, item.kind, t),
                  }))}
                />
                </>
              )}
            </SortableChartCard>
          );
            })}
          </div>
        </SortableContext>
      </DndContext>
    </Flex>
  );
};

export default memo(LoadChart);
