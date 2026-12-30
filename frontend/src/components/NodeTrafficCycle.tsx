import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { formatTime, formatUtcDay } from "@/components/status/slaFormat";
import { useAccount } from "@/contexts/AccountContext";
import type { NodeBasicInfo } from "@/contexts/NodeListContext";
import { useRPC2Call } from "@/contexts/RPC2Context";
import { normalizeLanguage } from "@/utils/language";
import { formatBytes } from "@/utils/unitHelper";
import {
  canReadTrafficCycle,
  countsDiffer,
  cycleDates,
  parseTrafficCycle,
  publishedTotal,
  type CycleSettings,
  type CycleStatus,
  type RecordedCycle,
  type TrafficCycle,
  type TrafficTotal,
} from "@/utils/trafficCycle";

const REFRESH_MS = 60_000;

const traffic = ({ up, down }: TrafficTotal) => `↑ ${formatBytes(up)} ↓ ${formatBytes(down)}`;

const CyclePeriod = ({ cycle, node }: { cycle: RecordedCycle; node: CycleSettings }) => {
  const { t, i18n } = useTranslation();
  const language = normalizeLanguage(i18n.language) || undefined;
  const dates = cycleDates(cycle, node);
  if (!dates) return <span>{t("trafficCycle.since", { date: formatUtcDay(cycle.period, language) })}</span>;
  // By the clock the cycle resets by, so that a reset at midnight reads as one from anywhere.
  return (
    <span>
      <time dateTime={dates.start}>{formatTime(dates.start, language, dates.timeZone)}</time>
      {" → "}
      <time dateTime={dates.end}>{formatTime(dates.end, language, dates.timeZone)}</time>
      {dates.timeZone && ` · ${dates.timeZone}`}
    </span>
  );
};

/** The node's own total and the dates of the cycle, as far as each is known. */
const CycleTraffic = ({ cycle, status, node }: CycleAnswer & { node: CycleSettings }) => {
  const { t } = useTranslation();
  // The last report may be from an earlier cycle, and so would its total be.
  if (cycle.defined && !cycle.present) return <p>{t("trafficCycle.pending")}</p>;

  const published = publishedTotal(status);
  const disabled = status?.quality?.traffic_cycle === "disabled";
  const amount = published
    ? traffic(published)
    : t(disabled ? "trafficCycle.disabled" : "trafficCycle.notReported");
  if (!cycle.defined) {
    return (
      <>
        <p>{amount}</p>
        {published && <p className="text-xs">{t("trafficCycle.agentDates")}</p>}
      </>
    );
  }

  const total = traffic({ up: cycle.in, down: cycle.out });
  return (
    <>
      <p className="flex flex-wrap gap-x-4">
        <span>{amount}</span>
        <CyclePeriod cycle={cycle} node={node} />
      </p>
      {!published && <p className="text-xs">{t("trafficCycle.panelCount", { total })}</p>}
      {published && countsDiffer(cycle) && (
        <p className="text-xs text-[var(--amber-11)]">{t("trafficCycle.differs", { total })}</p>
      )}
    </>
  );
};

/** Both answers of one round, so that the total and the dates are from the same moment. */
export interface CycleAnswer {
  cycle: TrafficCycle;
  /** Absent for a node that has not reported since the panel started. */
  status: CycleStatus | undefined;
}

export interface NodeTrafficCycleViewProps {
  node: CycleSettings;
  /** The last answer that arrived. It stays on screen when a later request fails. */
  answer: CycleAnswer | null;
  error: string | null;
}

/** What the item shows in each state, apart from the request that decides the state. */
export const NodeTrafficCycleView = ({ node, answer, error }: NodeTrafficCycleViewProps) => {
  const { t } = useTranslation();
  return (
    <div className="km-details-item km-node-traffic-cycle min-w-0 basis-full wrap-anywhere">
      <h2 className="text-base font-bold">{t("trafficCycle.title")}</h2>
      <div className="-mt-1 text-sm text-muted-foreground">
        {answer && <CycleTraffic {...answer} node={node} />}
        {!answer && !error && <p role="status">{t("loading")}</p>}
        {error && <p role="alert" className="text-red-500">{t("trafficCycle.error")}: {error}</p>}
      </div>
    </div>
  );
};

const TrafficCycleItem = ({ node }: { node: NodeBasicInfo }) => {
  const { call } = useRPC2Call();
  const { uuid } = node;
  const [state, setState] = useState<Omit<NodeTrafficCycleViewProps, "node">>({ answer: null, error: null });

  // Read again while the page is open: past a reset the first answer would name the wrong dates.
  useEffect(() => {
    let round = 0;
    const load = () => {
      if (document.hidden) return;
      const current = ++round;
      Promise.all([
        call("admin:getTrafficCycle", { client_uuid: uuid }).then(parseTrafficCycle),
        call<object, Record<string, CycleStatus>>("common:getNodesLatestStatus", {
          uuids: [uuid],
          include_ping: false,
        }),
      ])
        .then(([cycle, statuses]) => {
          if (current === round) setState({ answer: { cycle, status: statuses[uuid] }, error: null });
        })
        .catch((cause: unknown) => {
          const error = cause instanceof Error ? cause.message : String(cause);
          if (current === round) setState(({ answer }) => ({ answer, error }));
        });
    };
    load();
    const timer = window.setInterval(load, REFRESH_MS);
    document.addEventListener("visibilitychange", load);
    return () => {
      round = 0;
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", load);
    };
  }, [call, uuid]);

  return <NodeTrafficCycleView node={node} {...state} />;
};

/**
 * What a node used in its billing cycle and which dates that covers, for administrators.
 *
 * Anyone else gets nothing at all: the request lives in the child, so without it there is neither
 * a call the server would refuse nor an error for a visitor to look at.
 */
export const NodeTrafficCycle = ({ node }: { node: NodeBasicInfo | undefined }) => {
  const { account } = useAccount();
  if (!node || !canReadTrafficCycle(account)) return null;
  return <TrafficCycleItem key={node.uuid} node={node} />;
};
