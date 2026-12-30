import { useEffect, useState } from "react";
import { Card } from "@radix-ui/themes";
import { CalendarDays, Globe, Power, RefreshCw } from "lucide-react";
import { useTranslation } from "react-i18next";
import { formatTimeWithSeconds } from "@/components/status/slaFormat";
import { Button } from "@/components/ui/button";
import { useAccount } from "@/contexts/AccountContext";
import { useRPC2Call } from "@/contexts/RPC2Context";
import { cn } from "@/lib/utils";
import { normalizeLanguage } from "@/utils/language";
import {
  canReadNodeEvents,
  nextNodeEventLimit,
  NODE_EVENT_DAYS,
  NODE_EVENT_FIRST_LIMIT,
  NODE_EVENT_MAX_LIMIT,
  nodeEventChanges,
  nodeEventParams,
  parseNodeEventPage,
  type NodeEvent,
  type NodeEventPage,
} from "@/utils/nodeEvents";

const KINDS: Partial<Record<string, { icon: typeof Power; label: string; tone: string }>> = {
  reboot: {
    icon: Power,
    label: "nodeEvents.reboot",
    tone: "bg-[var(--orange-3)] text-[var(--orange-11)]",
  },
  ip_change: {
    icon: Globe,
    label: "nodeEvents.ipChange",
    tone: "bg-[var(--blue-3)] text-[var(--blue-11)]",
  },
};

const EventRow = ({ event }: { event: NodeEvent }) => {
  const { t, i18n } = useTranslation();
  // A kind this build has no name for is shown under the name the panel stored.
  const kind = KINDS[event.kind];
  const Icon = kind?.icon ?? CalendarDays;
  const fields = { bootId: t("nodeEvents.bootId"), ipv4: "IPv4", ipv6: "IPv6" };
  return (
    <li className="km-node-event relative flex gap-3 pb-3 before:absolute before:top-8 before:bottom-1 before:left-3.5 before:w-px before:bg-[var(--gray-a5)] last:pb-0 last:before:hidden">
      <span
        aria-hidden
        className={cn(
          "flex size-7 shrink-0 items-center justify-center rounded-full",
          kind?.tone ?? "bg-[var(--gray-3)] text-[var(--gray-11)]",
        )}
      >
        <Icon className="size-4" />
      </span>
      {/* One line per event where there is room; label, time and changes under each other where not. */}
      <div className="min-w-0 flex-1 gap-x-4 pt-1 text-xs text-muted-foreground wrap-anywhere lg:grid lg:grid-cols-[10rem_1fr_auto] lg:items-baseline">
        <div className="text-sm font-medium text-foreground">{kind ? t(kind.label) : event.kind}</div>
        <time dateTime={event.started_at} className="block tabular-nums lg:col-start-3">
          {formatTimeWithSeconds(event.started_at, normalizeLanguage(i18n.language) || undefined)}
        </time>
        <div className="lg:col-start-2 lg:row-start-1">
          {nodeEventChanges(event).map(({ field, from, to }) => (
            <div key={field} title={`${from} → ${to}`}>
              {fields[field]}{" "}
              <span className="font-mono">
                {/* A boot identity is a hash: its first characters tell two apart, as with a commit. */}
                {field === "bootId" ? `${from.slice(0, 8)} → ${to.slice(0, 8)}` : `${from} → ${to}`}
              </span>
            </div>
          ))}
        </div>
      </div>
    </li>
  );
};

export interface NodeEventPanelProps {
  /** The last answer that arrived. It stays on screen while a newer one loads or fails. */
  page: NodeEventPage | null;
  error: string | null;
  loading: boolean;
  onRefresh: () => void;
  onShowMore: () => void;
}

/** What the section shows in each state, apart from the request that decides the state. */
export const NodeEventPanel = ({ page, error, loading, onRefresh, onShowMore }: NodeEventPanelProps) => {
  const { t } = useTranslation();
  const shown = page?.events.length ?? 0;
  const hasMore = page !== null && shown < page.total;
  return (
    <Card className="km-node-events mx-auto mt-1 w-full max-w-[1100px]" aria-busy={loading}>
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <CalendarDays className="size-4 shrink-0 text-muted-foreground" />
          <h2 className="text-lg font-bold">{t("nodeEvents.title")}</h2>
        </div>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className="size-8 text-muted-foreground"
          title={t("common.refresh")}
          aria-label={t("common.refresh")}
          disabled={loading}
          onClick={onRefresh}
        >
          <RefreshCw className={cn(loading && "animate-spin")} />
        </Button>
      </div>

      <div className="mt-3 flex flex-col gap-3 text-sm">
        {error && (
          <div role="alert" className="flex flex-wrap items-center justify-between gap-2">
            <span className="min-w-0 text-red-500 wrap-anywhere">{t("nodeEvents.error")}: {error}</span>
            <Button type="button" variant="outline" size="sm" onClick={onRefresh}>
              {t("common.retry")}
            </Button>
          </div>
        )}
        {!page && loading && <p role="status" className="text-muted-foreground">{t("loading")}</p>}
        {page && shown === 0 && !error && (
          <p className="text-muted-foreground">{t("nodeEvents.empty")}</p>
        )}
        {page && shown > 0 && (
          <ol>{page.events.map((event) => <EventRow key={event.id} event={event} />)}</ol>
        )}
        {hasMore && (
          <div className="flex flex-wrap items-center gap-3">
            <span className="text-xs text-muted-foreground">{t("nodeEvents.showing", { shown, total: page.total })}</span>
            {!error && shown < NODE_EVENT_MAX_LIMIT && (
              <Button type="button" variant="outline" size="sm" disabled={loading} onClick={onShowMore}>
                {t("nodeEvents.showMore")}
              </Button>
            )}
          </div>
        )}
        {page && <p className="text-xs text-muted-foreground">{t("nodeEvents.note", { days: NODE_EVENT_DAYS })}</p>}
      </div>
    </Card>
  );
};

const NodeEvents = ({ uuid }: { uuid: string }) => {
  const { call } = useRPC2Call();
  const [limit, setLimit] = useState(NODE_EVENT_FIRST_LIMIT);
  const [revision, setRevision] = useState(0);
  // The answer is kept with the request it belongs to, so "loading" is derived rather than set.
  const request = `${limit}:${revision}`;
  const [answer, setAnswer] = useState<{
    request: string;
    page: NodeEventPage | null;
    error: string | null;
  }>({ request: "", page: null, error: null });

  useEffect(() => {
    let active = true;
    call<ReturnType<typeof nodeEventParams>, Partial<NodeEventPage>>("admin:getEvents", nodeEventParams(uuid, limit))
      .then((response) => {
        const page = parseNodeEventPage(response);
        if (active) setAnswer({ request, page, error: null });
      })
      .catch((cause: unknown) => {
        const error = cause instanceof Error ? cause.message : String(cause);
        if (active) setAnswer(({ page }) => ({ request, page, error }));
      });
    return () => {
      active = false;
    };
  }, [call, limit, request, uuid]);

  const loading = answer.request !== request;
  return (
    <NodeEventPanel
      page={answer.page}
      error={loading ? null : answer.error}
      loading={loading}
      onRefresh={() => setRevision((value) => value + 1)}
      onShowMore={() => setLimit(nextNodeEventLimit)}
    />
  );
};

/**
 * When a node rebooted or changed its public address, for administrators.
 *
 * Anyone else gets nothing at all: the request lives in the child, so without it there is neither
 * a call the server would refuse nor an error for a visitor to look at.
 */
export const NodeEventTimeline = ({ uuid }: { uuid: string | undefined }) => {
  const { account } = useAccount();
  // The method takes an empty uuid as "no filter" and would list every node's events here.
  if (!uuid || !canReadNodeEvents(account)) return null;
  return <NodeEvents key={uuid} uuid={uuid} />;
};
