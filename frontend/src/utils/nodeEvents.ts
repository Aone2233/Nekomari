/**
 * The reading side of `admin:getEvents`: who may ask, what to ask for, and how to read a row.
 *
 * In its own file because a module that exports both a component and plain functions breaks fast
 * refresh, and because each of these restates a rule the server already decided
 * (web/rpc/jsonrpc/admin.events.go, internal/eventlog), which a test should be able to check
 * without rendering anything.
 */
import { hasRoleAtLeast, type Account } from "@/contexts/AccountContext";

/** Events are deleted after 90 days, and the method looks back no further than that. */
export const NODE_EVENT_DAYS = 90;
export const NODE_EVENT_FIRST_LIMIT = 10;
const NODE_EVENT_STEP = 50;
/** The method caps a larger `limit` instead of refusing it, so asking for more changes nothing. */
export const NODE_EVENT_MAX_LIMIT = 500;

export interface NodeEvent {
  id: number;
  kind: string;
  started_at: string;
  /** A JSON object encoded as a string. Its fields depend on `kind`. */
  detail?: string;
}

export interface NodeEventPage {
  events: NodeEvent[];
  total: number;
}

export interface NodeEventChange {
  field: "bootId" | "ipv4" | "ipv6";
  from: string;
  to: string;
}

/**
 * `getEvents` is not in the server's tier table, which makes it administrator-only.
 *
 * `logged_in` is checked as well as the role because an absent role counts as `admin`, for panels
 * older than roles, and a guest's `/api/me` has none. The role alone would let every visitor of a
 * public node page send a request that can only be refused.
 */
export const canReadNodeEvents = (account: Account | null | undefined): boolean =>
  account?.logged_in === true && hasRoleAtLeast(account, "admin");

/**
 * Every value is a string because the method binds strings and refuses a JSON number. `days` is
 * always sent because the default is 7, which would hide most of what is kept.
 */
export const nodeEventParams = (uuid: string, limit: number) => ({
  client_uuid: uuid,
  days: String(NODE_EVENT_DAYS),
  limit: String(limit),
});

/**
 * "Show more" asks for a longer list, not for the next page. A page is an offset into a list that
 * grows at the top, so an event that arrives between two requests would repeat a row.
 */
export const nextNodeEventLimit = (limit: number): number =>
  Math.min(limit + NODE_EVENT_STEP, NODE_EVENT_MAX_LIMIT);

/** An answer without a list is an error: read as an empty one it would say nothing happened. */
export const parseNodeEventPage = (
  response: Partial<NodeEventPage> | null | undefined,
): NodeEventPage => {
  if (!Array.isArray(response?.events)) throw new Error("Unexpected admin:getEvents response");
  return { events: response.events, total: response.total ?? response.events.length };
};

const parseDetail = (detail: string | undefined): Record<string, unknown> => {
  try {
    const value: unknown = JSON.parse(detail || "{}");
    return value && typeof value === "object" ? (value as Record<string, unknown>) : {};
  } catch {
    return {};
  }
};

/**
 * What changed, as old and new values. A detail that cannot be read gives none, and the row still
 * shows: the event happened whether or not its detail is legible.
 */
export const nodeEventChanges = (event: NodeEvent): NodeEventChange[] => {
  const detail = parseDetail(event.detail);
  const pairs: Array<[NodeEventChange["field"], unknown]> = [
    ["bootId", [detail.previous_boot_id_hash, detail.boot_id_hash]],
    ["ipv4", detail.ipv4],
    ["ipv6", detail.ipv6],
  ];
  return pairs.flatMap(([field, pair]) => {
    const [from, to]: unknown[] = Array.isArray(pair) ? pair : [];
    return typeof from === "string" && from && typeof to === "string" && to
      ? [{ field, from, to }]
      : [];
  });
};
