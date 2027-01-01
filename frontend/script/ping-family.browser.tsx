import { createRoot } from "react-dom/client";
import i18next from "i18next";
import { I18nextProvider } from "react-i18next";
import { Theme } from "@radix-ui/themes";
import { Toaster } from "sonner";
import { AccountContext, type Role } from "../src/contexts/AccountContext";
import { NodeDetailsContext, type NodeDetail } from "../src/contexts/NodeDetailsContext";
import { PingTaskContext, usePingTask } from "../src/contexts/PingTaskContext";
import { PingTaskProvider } from "../src/contexts/PingTaskProvider";
import { AddButton } from "../src/pages/admin/pingTask";
import { TaskView } from "../src/pages/admin/pingTask_Task";
import { ServerView } from "../src/pages/admin/pingTask_Server";
import translations from "../src/i18n/locales/en.json";
import "@radix-ui/themes/styles.css";

// `?reorder` mounts a list of several tasks instead, `?lng=` and `?role=` choose language and role.
const query = new URLSearchParams(location.search);
const lng = query.get("lng") ?? "en";
const role = (query.get("role") ?? undefined) as Role | undefined;
const locales = import.meta.glob<{ default: object }>("../src/i18n/locales/*.json");

const i18n = i18next.createInstance();
await i18n.init({ lng, interpolation: { escapeValue: false }, resources: {
  en: { translation: translations },
  ...(lng !== "en" && { [lng]: { translation: (await locales[`../src/i18n/locales/${lng}.json`]()).default } }),
} });
const nodes = ["alpha", "beta", "gamma"].map((uuid, weight) => ({ uuid, name: uuid, weight })) as NodeDetail[];
const task = { id: 7, name: "IPv6 fixture", type: "auto", target: "example.test:80", reference: "gateway", target_family: "ipv6" as const, interval: 60, clients: ["alpha", "beta"], probe_attempts: 3, probe_spacing_ms: 200 };
const legacyTask = { id: 8, name: "Legacy fixture", type: "tcp", target: "legacy.example.test:80", interval: 60, clients: ["alpha"] };
const reorderTasks = ["Tokyo", "Osaka", ""].map((name, index) => ({
  id: 41 + index, name, type: "tcp", target: `target-${index}.example.test:80`, interval: 60, clients: ["alpha"],
}));
const calls: unknown[] = [];
let status = 200;
let body: unknown = { status: "success", data: { task_id: 8 } };
let refreshes = 0;
let held: { resolve: (response: Response) => void; status: number; body: unknown } | null = null;
let holdNext = false;
const scheduleRequests: Array<(response: Response) => void> = [];
window.fetch = async (input, init) => {
  if (String(input) === "/api/admin/ping/schedule-state") {
    return new Promise<Response>((resolve) => { scheduleRequests.push(resolve); });
  }
  if (String(input) === "/api/admin/ping/unknowns") {
    return new Response(JSON.stringify({status: "success", data: { items: [{ client: "alpha", reason: "dns_failure", time: "2026-11-12T12:00:00Z", count: 2, protocol: "tcp" }], limited: false }}), {status: 200});
  }
  if (String(input) === "/api/admin/ping") {
    return new Response(JSON.stringify({ status: "success", data: [] }), { status: 200 });
  }
  calls.push({ url: String(input), body: init?.body ? JSON.parse(String(init.body)) : null });
  if (holdNext) {
    holdNext = false;
    return new Promise<Response>((resolve) => { held = { resolve, status, body }; });
  }
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
};
Object.assign(window, { pingFamilyFixture: {
  calls: () => calls,
  refreshes: () => refreshes,
  respond: (nextStatus: number, nextBody: unknown) => { status = nextStatus; body = nextBody; },
  holdNext: () => { holdNext = true; },
  release: () => {
    if (!held) throw new Error("no held response");
    held.resolve(new Response(JSON.stringify(held.body), { status: held.status, headers: { "Content-Type": "application/json" } }));
    held = null;
  },
  scheduleRequests: () => scheduleRequests.length,
  replySchedule: (index: number, pending: boolean) => {
    const resolve = scheduleRequests[index];
    if (!resolve) throw new Error("missing schedule request");
    resolve(new Response(JSON.stringify({ status: "success", data: { reload_pending: pending } }), { status: 200 }));
  },
} });
export const ScheduleProbe = () => {
  const { schedulePending, refresh } = usePingTask();
  return <section id="schedule-probe"><output>{schedulePending === null ? "unknown" : String(schedulePending)}</output>
    <button onClick={refresh}>Refresh schedule</button></section>;
};
const account = { logged_in: true, username: "fixture", uuid: "fixture", sso_id: "", sso_type: "", "2fa_enabled": false, role };
createRoot(document.getElementById("root")!).render(
  <I18nextProvider i18n={i18n}>
    <Theme>
      <AccountContext.Provider value={{ account, loading: false, error: null, refresh: () => {} }}>
      <NodeDetailsContext.Provider value={{ nodeDetail: nodes, isLoading: false, error: null, refresh: () => {} }}>
        <PingTaskProvider><ScheduleProbe /></PingTaskProvider>
        <PingTaskContext.Provider value={{ pingTasks: [task], isLoading: false, error: null, refresh: () => { refreshes++; } }}>
          {query.has("reorder") ? <TaskView pingTasks={reorderTasks} /> : <>
          <section id="legacy"><AddButton /></section>
          <section id="draft"><AddButton pinnedFamilyAvailable /></section>
          <TaskView pingTasks={[task]} />
          <section id="legacy-task"><TaskView pingTasks={[legacyTask]} /></section>
          <ServerView pingTasks={[task]} />
          </>}
          <Toaster />
        </PingTaskContext.Provider>
      </NodeDetailsContext.Provider>
      </AccountContext.Provider>
    </Theme>
  </I18nextProvider>,
);
