/**
 * Presentation helpers for the SLA report (roadmap H1).
 *
 * In their own file rather than beside the component: a module that exports both a
 * component and plain functions breaks fast refresh, which is the same reason
 * `nodeTable/useIsSnapshotBackend.ts` lives outside `NodeTable.tsx`.
 *
 * The first two are exported because they are rules, not formatting. Each encodes a
 * decision the server already made — `has_data` separates "100%" from "nothing was
 * measured", and coverage is reported beside availability rather than folded into it —
 * and a rule that can only be checked by reading a component is a rule that will be
 * undone by the next change to that component. The fixture asserts on them directly.
 */

import type { SlaAvailability } from "@/types/Sla";
import { SLA_WINDOWS, type SlaWindow } from "@/types/Sla";

export const DEFAULT_WINDOW: SlaWindow = "24h";

/** percent renders a 0..1 fraction as a percentage with one decimal. */
export const percent = (fraction: number): string => `${(fraction * 100).toFixed(1)}%`;

/** duration renders a Go-style nanosecond duration in a readable unit. */
export const duration = (nanoseconds: number): string => {
  if (!nanoseconds || nanoseconds <= 0) return "—";
  const minutes = nanoseconds / 60_000_000_000;
  if (minutes < 60) return `${Math.round(minutes)}m`;
  const hours = minutes / 60;
  if (hours < 48) return `${hours.toFixed(1)}h`;
  return `${(hours / 24).toFixed(1)}d`;
};

/**
 * maintenanceExcludedText renders NodeReport.maintenance_excluded_seconds, or "" when nothing
 * was excluded.
 *
 * The wire field is seconds (Go's `int64`) while `duration` speaks nanoseconds, so the
 * conversion happens here rather than at the call site — a caller that forgot it would print
 * "0m" for a ten-minute window. Empty means "nothing to explain": zero and a missing field are
 * the ordinary case, and a badge saying "0m" would suggest an exclusion that did not happen.
 */
export const maintenanceExcludedText = (seconds: number | undefined): string => {
  if (!seconds || seconds <= 0) return "";
  return duration(seconds * 1_000_000_000);
};

/**
 * formatTime renders an instant in the reader's language **and names the zone**.
 *
 * 时区必须出现在屏幕上。SLA 报告的存在意义就是「把 URL 发给别人」，而故障起止时刻
 * 在每个查看者的浏览器里都是本地时间 —— 不标时区，同一份报告在两台机器上读起来就是
 * 两个不同的时刻，而屏幕上没有任何东西说明这件事。
 *
 * 每个时间戳自带时区缩写，而不是在页面顶部说一次：表格会分页、卡片会被单独截图、
 * 有人只复制一行，说一次的那种标注离开页面就丢了。
 *
 * `language` 传 i18next 的当前语言；不传则用浏览器默认，至少数字格式是对的。
 *
 * `timeZone` is for an instant that belongs to a zone of its own, such as the midnight a billing
 * cycle starts at. Without it the reader's zone applies.
 */
export const formatTime = (
  value: string | number | Date,
  language?: string,
  timeZone?: string,
): string => {
  if (value === null || value === undefined || value === "") return "—";
  const date = value instanceof Date ? value : new Date(value);
  if (Number.isNaN(date.getTime())) return "—";
  return date.toLocaleString(language, {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    timeZone,
    timeZoneName: "short",
  });
};

/**
 * formatUtcDay renders a calendar day that the server counts in UTC, and says so.
 *
 * `formatTime` would make it an instant, midnight UTC, which is still the day before for a reader
 * west of Greenwich.
 */
export const formatUtcDay = (day: string, language?: string): string =>
  new Date(day).toLocaleDateString(language, {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    timeZone: "UTC",
    timeZoneName: "short",
  });

/**
 * formatTimeWithSeconds renders the same labelled timestamp including seconds.
 *
 * Tooltips that display per-second samples (ping charts, instance charts) keep
 * their precision; the zone label still travels with the string.
 */
export const formatTimeWithSeconds = (
  value: string | number | Date,
  language?: string,
): string => {
  if (value === null || value === undefined || value === "") return "—";
  const date = value instanceof Date ? value : new Date(value);
  if (Number.isNaN(date.getTime())) return "—";
  return date.toLocaleString(language, {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    timeZoneName: "short",
  });
};

/**
 * formatTimeShort renders a compact, zone-labelled timestamp for dense chart
 * axes and tables: month/day hour:minute plus the zone abbreviation.
 */
export const formatTimeShort = (
  value: string | number | Date,
  language?: string,
): string => {
  if (value === null || value === undefined || value === "") return "—";
  const date = value instanceof Date ? value : new Date(value);
  if (Number.isNaN(date.getTime())) return "—";
  return date.toLocaleString(language, {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    timeZoneName: "short",
  });
};

/**
 * formatTimeOfDay renders hour:minute plus the zone abbreviation, for the
 * time-only chart axes whose window stays inside a single day.
 */
export const formatTimeOfDay = (
  value: string | number | Date,
  language?: string,
): string => {
  if (value === null || value === undefined || value === "") return "—";
  const date = value instanceof Date ? value : new Date(value);
  if (Number.isNaN(date.getTime())) return "—";
  return date.toLocaleTimeString(language, {
    hour: "2-digit",
    minute: "2-digit",
    timeZoneName: "short",
  });
};

/**
 * availabilityText returns what the availability cell should say.
 *
 * A figure of zero with no evidence behind it must never be rendered as "0.0%": that is
 * the shape a dead node takes, and the silent case is the one nobody notices.
 */
export const availabilityText = (
  availability: SlaAvailability | undefined,
  t: (key: string) => string,
): string => {
  if (!availability || !availability.has_data) return t("status.noData");
  return percent(availability.fraction);
};

/** coverageText formats the server's observed-span ratio, not full-window coverage. */
export const coverageText = (
  observed: number,
  expected: number,
  coverage: number,
  t: (key: string) => string,
): string => {
  if (!observed) return t("status.noData");
  return t("status.coverageOf")
    .replace("{{observed}}", String(observed))
    .replace("{{expected}}", String(expected))
    .replace("{{percent}}", percent(coverage));
};

/**
 * windowCoverageText formats the server's full-window ratio, the figure `coverageText`
 * deliberately does not show. An empty string means "do not render": the field is
 * absent on reports from servers older than v1.7.24, and the older denominator-less
 * span figure must keep working on its own.
 */
export const windowCoverageText = (
	windowBuckets: number | undefined,
	windowCoverage: number | undefined,
	t: (key: string) => string,
): string => {
	if (!windowBuckets || windowCoverage === undefined) return "";
	return t("status.windowCoverage").replace("{{percent}}", percent(windowCoverage));
};

/**
 * windowFromLocation reads the window out of the URL, falling back to the default.
 *
 * In the URL so a report can be shared with its window rather than only its host —
 * the point of a status page is that it can be sent to someone.
 */
export const windowFromLocation = (search: string): SlaWindow => {
  const requested = new URLSearchParams(search).get("window");
  const match = SLA_WINDOWS.find((window) => window === requested);
  return match ?? DEFAULT_WINDOW;
};
