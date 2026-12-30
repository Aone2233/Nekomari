/**
 * The reading side of `admin:getTrafficCycle`: who may ask, what an answer means, and which dates it
 * stands for.
 *
 * In its own file because a module that exports both a component and plain functions breaks fast
 * refresh, and because each of these restates a rule the server already decided
 * (web/rpc/jsonrpc/admin.trafficcycle.go, internal/cycle), which a test should be able to check
 * without rendering anything.
 */
import { hasRoleAtLeast, type Account } from "@/contexts/AccountContext";
import type { NodeBasicInfo } from "@/contexts/NodeListContext";

/** Bytes a node sent and received. */
export interface TrafficTotal {
  up: number;
  down: number;
}

/**
 * What the panel recorded for the current cycle. `in` is what the node sent and `out` what it
 * received, because the accumulator files `TotalUp` under `in`.
 */
export interface RecordedCycle {
  defined: true;
  present: true;
  /** The UTC day the cycle started on. The time of day is not part of the answer. */
  period: string;
  /** The panel's own count. */
  in: number;
  out: number;
  /** What the node reported beside it. */
  agent_in: number;
  agent_out: number;
  /** When the counted report was taken, so always a moment inside the cycle. */
  updated_at: string;
}

export type TrafficCycle =
  | { defined: false }
  | { defined: true; present: false }
  | RecordedCycle;

/** The fields of `common:getNodesLatestStatus` that carry the published billing-cycle total. */
export interface CycleStatus {
  traffic_up: number | null;
  traffic_down: number | null;
  quality?: Record<string, string> | null;
}

export type CycleSettings = Pick<
  NodeBasicInfo,
  | "cycle_mode"
  | "cycle_reset_day"
  | "cycle_reset_time"
  | "cycle_interval_days"
  | "cycle_anchor_at"
  | "cycle_timezone"
>;

export interface CycleDates {
  start: string;
  end: string;
  /** The zone the cycle is defined in. Absent when the settings name none. */
  timeZone?: string;
}

/**
 * `getTrafficCycle` is not in the server's tier table, which makes it administrator-only, unlike the
 * forecast. `logged_in` is checked as well as the role because an absent role counts as `admin`, for
 * panels older than roles, and a guest's `/api/me` has none.
 */
export const canReadTrafficCycle = (account: Account | null | undefined): boolean =>
  account?.logged_in === true && hasRoleAtLeast(account, "admin");

/** Anything else is an error: read as "not defined" it would claim something about the node. */
export const parseTrafficCycle = (response: unknown): TrafficCycle => {
  if (typeof (response as TrafficCycle | null)?.defined !== "boolean") {
    throw new Error("Unexpected admin:getTrafficCycle response");
  }
  return response as TrafficCycle;
};

/**
 * The total the panel publishes for a node, or null when it publishes none. `agent_in` is no
 * substitute: it is stored without asking whether the node keeps a cycle total at all, so a node that
 * does not reads as zero there.
 */
export const publishedTotal = (status: CycleStatus | null | undefined): TrafficTotal | null =>
  typeof status?.traffic_up === "number" && typeof status.traffic_down === "number"
    ? { up: status.traffic_up, down: status.traffic_down }
    : null;

/** Further apart than the 5% at which the server logs and the forecast page turns amber. */
export const countsDiffer = (cycle: RecordedCycle): boolean =>
  [[cycle.in, cycle.agent_in], [cycle.out, cycle.agent_out]].some(
    ([panel, node]) => node > 0 && Math.abs(panel - node) * 100 > 5 * node,
  );

const DAY_MS = 86_400_000;

/** `fixed_days` and `manual`: equal lengths counted from a set moment. */
const fixedCycle = (node: CycleSettings, at: number) => {
  const anchor = Date.parse(node.cycle_anchor_at ?? "");
  const length = (node.cycle_interval_days ?? 0) * DAY_MS;
  const start = anchor + Math.floor((at - anchor) / length) * length;
  return { start, end: start + length };
};

/** `monthly`: from one reset to the next, by the clock of the node's zone. */
const monthlyCycle = (node: CycleSettings, at: number, clock: Intl.DateTimeFormat) => {
  /** What that clock shows at a moment, read as if it were UTC. */
  const shown = (moment: number) => {
    const part = Object.fromEntries(
      clock.formatToParts(moment).map(({ type, value }) => [type, Number(value)]),
    );
    return Date.UTC(part.year, part.month - 1, part.day, part.hour, part.minute, part.second);
  };
  // As Go's time.Date does it, so a midnight that a clock change skips lands on the same moment.
  const midnight = (year: number, month: number, day: number) => {
    const wanted = Date.UTC(year, month, day);
    const offset = (moment: number) => shown(moment) - moment;
    return wanted - offset(wanted - offset(wanted));
  };
  const [hours, minutes, seconds] = (node.cycle_reset_time || "0:0:0").split(":").map(Number);
  const resetTime = ((hours * 60 + minutes) * 60 + seconds) * 1000;
  const today = new Date(shown(at - resetTime));
  const reset = (monthsAhead: number) => {
    const year = today.getUTCFullYear();
    const month = today.getUTCMonth() + monthsAhead;
    const lastDay = new Date(Date.UTC(year, month + 1, 0)).getUTCDate();
    // A month without the reset day resets on the 1st of the next one.
    return midnight(year, month, Math.min(node.cycle_reset_day ?? NaN, lastDay + 1)) + resetTime;
  };
  const latest = at < reset(0) ? -1 : 0;
  return { start: reset(latest), end: reset(latest + 1) };
};

/**
 * The exact dates of a recorded cycle, or null when only the day in `period` is certain.
 *
 * The answer names no more than that day, so the dates come from the node's settings and count only
 * if they start on it. They do not when the settings changed after this page read them. A monthly
 * cycle without a zone of its own resets by the panel's clock, which no answer names either.
 */
export const cycleDates = (cycle: RecordedCycle, node: CycleSettings): CycleDates | null => {
  const timeZone = node.cycle_timezone || undefined;
  if (node.cycle_mode === "monthly" && !timeZone) return null;
  try {
    const clock = new Intl.DateTimeFormat("en-US", {
      timeZone,
      hourCycle: "h23",
      year: "numeric",
      month: "numeric",
      day: "numeric",
      hour: "numeric",
      minute: "numeric",
      second: "numeric",
    });
    const at = Date.parse(cycle.updated_at);
    const { start, end } =
      node.cycle_mode === "monthly" ? monthlyCycle(node, at, clock) : fixedCycle(node, at);
    const dates = { start: new Date(start).toISOString(), end: new Date(end).toISOString(), timeZone };
    return dates.start.slice(0, 10) === cycle.period ? dates : null;
  } catch {
    // A RangeError: a zone the server knows and this browser does not, or settings that give no date.
    return null;
  }
};
