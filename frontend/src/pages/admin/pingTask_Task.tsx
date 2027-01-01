import NodeSelectorDialog from "@/components/NodeSelectorDialog";
import { ReorderHandle } from "@/components/admin/ReorderHandle";
import { RequireRole } from "@/components/admin/RequireRole";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { hasRoleAtLeast, useAccount } from "@/contexts/AccountContext";
import { useNodeDetails } from "@/contexts/NodeDetailsContext";
import { usePingTask, type PingTask } from "@/contexts/PingTaskContext";
import {
  DndContext,
  KeyboardSensor,
  MouseSensor,
  TouchSensor,
  closestCenter,
  useSensor,
  useSensors,
  type DragEndEvent,
} from "@dnd-kit/core";
import {
  SortableContext,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import {
  Button,
  Callout,
  Checkbox,
  Dialog,
  Flex,
  IconButton,
  Select,
  Text,
  TextField,
} from "@radix-ui/themes";
import { MoreHorizontal, Pencil, Radar, Trash } from "lucide-react";
import React from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { ApiResponseError, requireApiSuccess } from "@/lib/apiResponse";
import { reorderAccessibility } from "@/lib/reorder";
import { PingFamilyDiagnostic } from "./PingFamilyDiagnostic";
import { PingUnknownDiagnostic } from "./PingUnknownDiagnostic";

/**
 * 目标预检结果。后端 admin:netcheck 返回 pkg/netcheck.Report。
 * verdict 取值见 pkg/netcheck：both_ok / icmp_only / tcp_only /
 * tcp_ok_icmp_untested / icmp_denied / unreachable / dns_failure
 */
type ProbeState = {
  loading: boolean;
  error?: string;
  verdict?: string;
  summary?: string;
  advice?: string;
  probedFrom?: string;
};

/** 判定 -> 提示配色：绿=都好，黄=只有一种能用，红=不可达/没测成 */
const verdictColor = (v?: string): "green" | "amber" | "red" | "gray" => {
  switch (v) {
    case "both_ok":
      return "green";
    case "icmp_only":
    case "tcp_only":
      return "amber";
    case "tcp_ok_icmp_untested":
      return "gray";
    case "unreachable":
    case "dns_failure":
    case "icmp_denied":
      return "red";
    default:
      return "gray";
  }
};

const getTaskSortableId = (task: { id?: number; name?: string; target?: string }) =>
  task.id !== undefined
    ? `id-${task.id}`
    : `tmp-${task.name ?? ""}-${task.target ?? ""}`;

/** Adding a task requires a name, but a stored one can lack it. Then the target tells it apart. */
const getTaskLabel = (task: PingTask) => task.name || task.target || "";

export const TaskView = ({ pingTasks }: { pingTasks: PingTask[] }) => {
  const { t } = useTranslation();
  const { refresh } = usePingTask();
  const { nodeDetail } = useNodeDetails();
  const { account } = useAccount();
  const canReorder = hasRoleAtLeast(account, "operator");
  const sensors = useSensors(
    useSensor(MouseSensor, {
      activationConstraint: {
        distance: 10,
      },
    }),
    useSensor(TouchSensor, {
      activationConstraint: {
        delay: 200,
        tolerance: 5,
      },
    }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates })
  );

  // 过滤已删除的节点
  const processedTasks = React.useMemo(() => {
    if (!pingTasks)
      return [] as (PingTask & {
        __allClientsDeleted?: boolean;
        __originalCount?: number;
      })[];
    const nodeUuidSet = new Set(nodeDetail.map((n) => n.uuid));
    return pingTasks.map((task) => {
      const original = task.clients || [];
      const existing = original.filter((uuid) => nodeUuidSet.has(uuid));
      const allDeleted = original.length > 0 && existing.length === 0;
      return {
        ...task,
        clients: existing,
        __allClientsDeleted: allDeleted,
        __originalCount: original.length,
      };
    });
  }, [pingTasks, nodeDetail]);

  const [localTasks, setLocalTasks] = React.useState(processedTasks);

  // 任务列表变化时把本地（可拖拽排序的）副本同步回派生值。改成渲染期调整
  // （React 官方推荐的 "adjust state during render"）：effect 里同步 setState
  // 会被 react-hooks/set-state-in-effect 报告。哨兵以 null 起步，因为 effect
  // 的挂载调用并非空操作——它会把 localTasks 重写为 processedTasks。
  // processedTasks 已被 useMemo 记忆在 [pingTasks, nodeDetail] 上，以它作为
  // 守卫即覆盖原 effect 的整个依赖集。
  const [previousProcessedTasks, setPreviousProcessedTasks] =
    React.useState<typeof processedTasks | null>(null);
  if (previousProcessedTasks !== processedTasks) {
    setPreviousProcessedTasks(processedTasks);
    setLocalTasks(processedTasks);
  }

  const handleDragEnd = async (event: DragEndEvent) => {
    const { active, over } = event;
    if (!over || active.id === over.id) return;

    const oldIndex = localTasks.findIndex(
      (task) => getTaskSortableId(task) === String(active.id)
    );
    const newIndex = localTasks.findIndex(
      (task) => getTaskSortableId(task) === String(over.id)
    );
    if (oldIndex < 0 || newIndex < 0) return;

    const previousTasks = Array.from(localTasks);
    const reorderedTasks = Array.from(localTasks);
    const [reorderedItem] = reorderedTasks.splice(oldIndex, 1);
    reorderedTasks.splice(newIndex, 0, reorderedItem);

    setLocalTasks(reorderedTasks);

    const orderData = reorderedTasks.reduce((acc, task, index) => {
      if (task.id !== undefined) {
        acc[String(task.id)] = index;
      }
      return acc;
    }, {} as Record<string, number>);

    try {
      const response = await fetch("/api/admin/ping/order", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(orderData),
      });

      if (!response.ok) {
        const data = await response.json().catch(() => ({}));
        throw new Error(data?.message || t("common.error"));
      }
    } catch (error: any) {
      setLocalTasks(previousTasks);
      toast.error(error?.message || t("common.error"));
      refresh();
    }
  };

  return (
    <div className="km-page-admin-pingtask-task km-pingtask-task-table rounded-xl overflow-hidden">
      {/* Around the table, not in it: dnd-kit renders its announcements here, in a <div>. */}
      <DndContext
        sensors={sensors}
        collisionDetection={closestCenter}
        onDragEnd={handleDragEnd}
        accessibility={reorderAccessibility(
          t,
          localTasks.map((task) => ({
            id: getTaskSortableId(task),
            name: getTaskLabel(task),
          })),
          canReorder
        )}
      >
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-10" aria-label={t("common.sort")}></TableHead>
              <TableHead>{t("common.name")}</TableHead>
              <TableHead>{t("common.server")}</TableHead>
              <TableHead>{t("ping.target")}</TableHead>
              <TableHead>{t("common.type")}</TableHead>
              <TableHead>{t("ping.interval")}</TableHead>
              <TableHead>{t("common.action")}</TableHead>
            </TableRow>
          </TableHeader>
          <SortableContext
            items={localTasks.map((task) => getTaskSortableId(task))}
            strategy={verticalListSortingStrategy}
          >
            <TableBody>
              {localTasks.map((task) => (
                <Row
                  key={getTaskSortableId(task)}
                  task={task}
                  canReorder={canReorder}
                />
              ))}
            </TableBody>
          </SortableContext>
        </Table>
      </DndContext>
    </div>
  );
};

const Row = ({
  task,
  canReorder,
}: {
  task: PingTask & { __allClientsDeleted?: boolean; __originalCount?: number };
  canReorder: boolean;
}) => {
  const { t } = useTranslation();
  const { refresh } = usePingTask();
  const { nodeDetail } = useNodeDetails();
  const sortableId = getTaskSortableId(task);
  const { attributes, listeners, setNodeRef, transform, transition } =
    useSortable({ id: sortableId, disabled: !canReorder });
  const style = {
    transform: CSS.Transform.toString(transform),
    transition,
  };
  const [editOpen, setEditOpen] = React.useState(false);
  const [editSaving, setEditSaving] = React.useState(false);
  const [deleteOpen, setDeleteOpen] = React.useState(false);
  const [deleteLoading, setDeleteLoading] = React.useState(false);
  const [form, setForm] = React.useState({
    name: task.name || "",
    type: task.type || "icmp",
    target: task.target || "",
    clients: task.clients || [],
    default_on: task.default_on || false,
    interval: task.interval || 60,
    reference: task.reference || "",
    probe_attempts: task.probe_attempts || 0,
    probe_spacing_ms: task.probe_spacing_ms || 200,
    probe_timeout_ms: task.probe_timeout_ms || 0,
    http_mode: task.http_mode || "legacy",
    http_probe_method: task.http_probe_method || "",
    http_expected_status: task.http_expected_status || "200-399",
    ip_version_preference: task.ip_version_preference || "auto",
  });
  const [probe, setProbe] = React.useState<ProbeState | null>(null);
  const hasIgnoredPinnedOptions = !!task.target_family && (
    (task.probe_attempts ?? 0) !== 0 || (task.probe_spacing_ms ?? 0) !== 0 ||
    (task.probe_timeout_ms ?? 0) !== 0 || !!task.http_mode ||
    !!task.http_probe_method ||
    !!task.http_expected_status || !!task.ip_version_preference
  );

  // 目标预检：在保存前先探测目标，避免选了目标不答应的协议
  // （监测任务类型是每个任务一个，选错会恒定 100% 丢包）
  const runProbe = () => {
    const target = form.target.trim();
    if (!target) {
      toast.error(t("ping.target"));
      return;
    }
    setProbe({ loading: true });
    fetch("/api/admin/ping/netcheck", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ target, timeout_ms: 3000 }),
    })
      .then(async (res) => {
        const data = await res.json().catch(() => ({}));
        if (!res.ok) throw new Error(data?.message || t("common.error"));
        return data;
      })
      .then((data) => {
        const rep = data?.data?.report ?? data?.report ?? {};
        setProbe({
          loading: false,
          verdict: rep.verdict,
          summary: rep.summary,
          advice: rep.advice,
          probedFrom: data?.data?.probed_from,
        });
      })
      .catch((err) =>
        setProbe({ loading: false, error: String(err?.message || err) }),
      );
  };

  const submitEdit = (newForm: typeof form) => {
    if (!newForm.default_on && newForm.clients.length === 0) {
      toast.error(t("ping.default_on_description"));
      return;
    }
    setEditSaving(true);
    fetch("/api/admin/ping/edit", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        tasks: [
          {
            id: task.id,
            name: newForm.name,
            type: newForm.type,
            target: newForm.target,
            reference: newForm.reference,
            default_on: newForm.default_on,
            clients: newForm.clients,
            interval: newForm.interval,
            ...(!task.target_family ? { probe_attempts: newForm.probe_attempts,
            probe_spacing_ms: newForm.probe_spacing_ms,
            probe_timeout_ms: newForm.probe_timeout_ms,
            http_mode: newForm.http_mode,
            http_probe_method: newForm.http_probe_method,
            http_expected_status: newForm.http_expected_status,
            ip_version_preference: newForm.ip_version_preference } : {}),
          },
        ],
      }),
    })
      .then((response) => requireApiSuccess(response, t("common.error")))
      .then(() => {
        setEditOpen(false);
        toast.success(t("common.updated_successfully"));
        refresh();
      })
      .catch((error) => {
        if (error instanceof ApiResponseError && error.committed) {
          setEditOpen(false);
          refresh();
          toast.error(error.message, { duration: 15000 });
        } else {
          toast.error(error.message);
        }
      })
      .finally(() => setEditSaving(false));
  };

  // 编辑提交
  const handleEdit = (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    submitEdit(form);
  };

  // 删除
  const handleDelete = () => {
    setDeleteLoading(true);
    fetch("/api/admin/ping/delete", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ id: [task.id] }),
    })
      .then((response) => requireApiSuccess(response, t("common.error")))
      .then(() => {
        setDeleteOpen(false);
        toast.success(t("common.deleted_successfully"));
        refresh();
      })
      .catch((error) => {
        if (error instanceof ApiResponseError && error.committed) {
          setDeleteOpen(false);
          refresh();
          toast.error(error.message, { duration: 15000 });
        } else {
          toast.error(error.message);
        }
      })
      .finally(() => setDeleteLoading(false));
  };

  return (
    <TableRow ref={setNodeRef} style={style}>
      <TableCell>
        <RequireRole minRole="operator">
          <ReorderHandle
            name={getTaskLabel(task)}
            sortable={{ attributes, listeners }}
          />
        </RequireRole>
      </TableCell>
      <TableCell>{task.name}</TableCell>
      <TableCell>
        <Flex gap="2" align="center">
          {task.clients && task.clients.length > 0
            ? (() => {
                const skipped = new Set(task.skipped_clients ?? []);
                const names = task.clients.map((uuid) => {
                  const name =
                    nodeDetail.find((node) => node.uuid === uuid)?.name || uuid;
                  // Mark the ones the scheduler will skip. Without this the only
                  // symptom is a node that never produces a curve, which reads as a
                  // broken target rather than a structural mismatch.
                  return skipped.has(uuid) ? `${name} (${t("ping.skipped_family", "地址族不匹配，已跳过")})` : name;
                });
                const joined = names.join(", ");
                return joined.length > 40
                  ? joined.slice(0, 40) + "..."
                  : joined;
              })()
            : t("common.none")}
          {task.default_on && (
            <span className="text-xs text-accent-11">
              {t("ping.default_on_short")}
            </span>
          )}
          <NodeSelectorDialog
            value={form.clients ?? []}
            onChange={(uuids) => {
              const nextForm = { ...form, clients: uuids };
              setForm(nextForm);
              submitEdit(nextForm);
            }}
          >
            <IconButton
              variant="ghost"
              title={t("common.select_clients", "Select clients")}
              aria-label={t("common.select_clients", "Select clients")}
            >
              <MoreHorizontal size="16" />
            </IconButton>
          </NodeSelectorDialog>
        </Flex>
      </TableCell>
      <TableCell>
        {task.target}{task.target_family && ` (${task.target_family.toUpperCase()})`}
        {task.target_family && <div className="mt-1"><PingFamilyDiagnostic
          key={JSON.stringify([task.id, task.target_family, task.type, task.target, task.reference, task.clients])}
          task={task} /></div>}
        {hasIgnoredPinnedOptions && <div role="note" className="mt-1 text-xs text-amber-11">{t("ping.pinnedSavedOptionsIgnored")}</div>}
        {!task.target_family && task.id && <div className="mt-1"><PingUnknownDiagnostic taskID={task.id} /></div>}
      </TableCell>
      <TableCell>{task.type}</TableCell>
      <TableCell>{task.interval}</TableCell>
      <TableCell className="flex items-center gap-2">
        {/* 编辑按钮 */}
        <Dialog.Root open={editOpen} onOpenChange={setEditOpen}>
          <Dialog.Trigger>
            <IconButton
              variant="soft"
              title={t("common.edit", "Edit")}
              aria-label={t("common.edit", "Edit")}
            >
              <Pencil size="16" />
            </IconButton>
          </Dialog.Trigger>
          <Dialog.Content className="km-pingtask-task-form">
            <Dialog.Title>{t("common.edit")}</Dialog.Title>
            <form onSubmit={handleEdit} className="flex flex-col gap-2">
              <label>{t("common.name")}</label>
              <TextField.Root
                value={form.name}
                onChange={(e) =>
                  setForm((f) => ({ ...f, name: e.target.value }))
                }
                required
              />
              <label>{t("common.type")}</label>
              <Select.Root
                value={form.type}
                disabled={!!task.target_family}
                onValueChange={(v) =>
                  setForm((f) => ({ ...f, type: v as any }))
                }
              >
                <Select.Trigger />
                <Select.Content>
                  <Select.Item value="icmp">ICMP</Select.Item>
                  <Select.Item value="tcp">TCP</Select.Item>
                  <Select.Item value="auto">
                    Auto (probe the target and pick a protocol it answers)
                  </Select.Item>
                  <Select.Item value="dual">
                    Dual (probe with ICMP and TCP, report both)
                  </Select.Item>
                  <Select.Item value="http">HTTP</Select.Item>
                </Select.Content>
              </Select.Root>
              <label>{t("ping.target")}</label>
              <TextField.Root
                value={form.target}
                disabled={!!task.target_family}
                onChange={(e) => {
                  setForm((f) => ({ ...f, target: e.target.value }));
                  setProbe(null); // 目标改了，旧结论作废
                }}
                required
              />
              <Text size="1" color="gray">
                {task.target_family
                  ? t("ping.family_locked", { family: task.target_family.toUpperCase() })
                  : t("ping.family_legacy_edit_hint")}
              </Text>
              <Flex align="center" gap="2" wrap="wrap">
                <Button
                  type="button"
                  variant="soft"
                  size="1"
                  disabled={probe?.loading}
                  onClick={runProbe}
                >
                  <Radar size="14" />
                  {probe?.loading
                    ? t("ping.probing", "Probing…")
                    : t("ping.probe_target", "Check target")}
                </Button>
                {probe && !probe.loading && probe.summary && (
                  <Text size="1" color={verdictColor(probe.verdict)} weight="medium">
                    {probe.summary}
                  </Text>
                )}
              </Flex>
              {probe?.error && (
                <Text size="1" color="red">
                  {probe.error}
                </Text>
              )}
              {probe && !probe.loading && probe.advice && (
                <Callout.Root size="1" color={verdictColor(probe.verdict)}>
                  <Callout.Text>
                    {probe.advice}
                    <Text as="div" size="1" color="gray" mt="1">
                      {t(
                        "ping.probed_from_server",
                        "Probed from the panel server — the verdict reflects that vantage point.",
                      )}
                    </Text>
                  </Callout.Text>
                </Callout.Root>
              )}
              <label>
                {t("ping.reference", "Reference target (optional)")}
              </label>
              <TextField.Root
                value={form.reference}
                disabled={!!task.target_family}
                onChange={(e) =>
                  setForm((f) => ({ ...f, reference: e.target.value }))
                }
                placeholder={t(
                  "ping.reference_placeholder",
                  "e.g. your gateway — probed alongside the target",
                )}
              />
              <label className="text-sm font-normal text-gray-500">
                {t(
                  "ping.reference_hint",
                  "Probed in the same cycle and reported as role=reference, so the two series can be compared on one chart.",
                )}
              </label>
              <label>{t("common.server")}</label>
              <Flex direction="column" gap="2">
                <NodeSelectorDialog
                  value={form.clients}
                  onChange={(v) => setForm((f) => ({ ...f, clients: v }))}
                />
                <label className="text-sm font-normal text-gray-500">
                  {t("common.selected", { count: form.clients.length })}
                </label>
                <label className="flex min-h-10 items-center gap-2 text-sm font-normal">
                  <Checkbox
                    checked={form.default_on}
                    onCheckedChange={(checked) =>
                      setForm((f) => ({ ...f, default_on: !!checked }))
                    }
                  />
                  <span>{t("ping.default_on")}</span>
                </label>
                <label className="text-sm font-normal text-gray-500">
                  {t("ping.default_on_description")}
                </label>
              </Flex>
              <label>
                {t("ping.interval")} ({t("time.second")})
              </label>
              <TextField.Root
                type="number"
                value={form.interval}
                onChange={(e) =>
                  setForm((f) => ({ ...f, interval: Number(e.target.value) }))
                }
                required
              />
              {task.target_family ? <Text size="2" color="gray">{t("ping.pinnedOptionsUnsupported", "Advanced probe options are not supported for family-pinned tasks.")}</Text> : <details className="rounded border border-gray-200 p-3">
                <summary className="cursor-pointer text-sm font-medium">
                  {t("ping.probeTruth", "Probe truth (optional)")}
                </summary>
                <Flex direction="column" gap="2" className="mt-3">
                  <Text size="2" color="amber">{t("ping.legacyOptionsWarning", "Older Agents may ignore these settings. IP preference and unknown-error reporting require v1.8.1; Agent version alone does not prove capability.")}</Text>
                  <label className="text-sm">{t("ping.probeAttempts", "Attempts per cycle (0 = legacy single probe)")}</label>
                  <TextField.Root
                    type="number"
                    min={0}
                    max={10}
                    value={form.probe_attempts}
                    onChange={(e) => setForm((f) => ({ ...f, probe_attempts: Number(e.target.value) }))}
                  />
                  <label className="text-sm font-normal text-gray-500">
                    {t(
                      "ping.probeAttemptsHint",
                      "1 = a single probe (loss is binary). 2+ gives a loss ratio, but makes the target write its response that many times per cycle.",
                    )}
                  </label>
                  <label className="text-sm">{t("ping.probeSpacing", "Spacing between attempts (ms)")}</label>
                  <TextField.Root
                    type="number"
                    min={50}
                    max={1000}
                    value={form.probe_spacing_ms}
                    onChange={(e) => setForm((f) => ({ ...f, probe_spacing_ms: Number(e.target.value) }))}
                  />
                  <label className="text-sm">{t("ping.httpMode", "HTTP mode")}</label>
                  <Select.Root
                    value={form.http_mode}
                    onValueChange={(value) => setForm((f) => ({ ...f, http_mode: value as typeof f.http_mode }))}
                  >
                    <Select.Trigger />
                    <Select.Content>
                      <Select.Item value="legacy">legacy (4xx/5xx = failure)</Select.Item>
                      <Select.Item value="status_aware">status_aware (reachable separately)</Select.Item>
                    </Select.Content>
                  </Select.Root>
                  <label className="text-sm">{t("ping.httpProbeMethod", "Probe method")}</label>
                  <Select.Root
                    value={form.http_probe_method}
                    onValueChange={(value) => setForm((f) => ({ ...f, http_probe_method: value as typeof f.http_probe_method }))}
                  >
                    <Select.Trigger />
                    <Select.Content>
                      <Select.Item value="">default (GET, full page)</Select.Item>
                      <Select.Item value="head">headers only (HEAD, falls back to GET)</Select.Item>
                      <Select.Item value="range">1 byte only (Range)</Select.Item>
                    </Select.Content>
                  </Select.Root>
                  <label className="text-sm font-normal text-gray-500">
                    {t(
                      "ping.httpProbeMethodHint",
                      "HEAD/Range only change the load on the target, not the meaning of latency/TTFB; targets that reject HEAD fall back to GET once.",
                    )}
                  </label>
                  <label className="text-sm">{t("ping.httpExpected", "Expected HTTP status (e.g. 200-399)")}</label>
                  <TextField.Root
                    value={form.http_expected_status}
                    onChange={(e) => setForm((f) => ({ ...f, http_expected_status: e.target.value }))}
                  />
                  <label className="text-sm">{t("ping.ipPreference", "IP version preference")}</label>
                  <Select.Root
                    value={form.ip_version_preference}
                    onValueChange={(value) => setForm((f) => ({ ...f, ip_version_preference: value as typeof f.ip_version_preference }))}
                  >
                    <Select.Trigger />
                    <Select.Content>
                      <Select.Item value="auto">auto</Select.Item>
                      <Select.Item value="4">IPv4</Select.Item>
                      <Select.Item value="6">IPv6</Select.Item>
                    </Select.Content>
                  </Select.Root>
                </Flex>
              </details>}
              <Flex gap="2" justify="end" className="mt-4">
                <Dialog.Close>
                  <Button
                    variant="soft"
                    color="gray"
                    type="button"
                    onClick={() => setEditOpen(false)}
                  >
                    {t("common.cancel")}
                  </Button>
                </Dialog.Close>
                <Button variant="solid" type="submit" disabled={editSaving}>
                  {t("common.save")}
                </Button>
              </Flex>
            </form>
          </Dialog.Content>
        </Dialog.Root>
        {/* 删除按钮 */}
        <Dialog.Root open={deleteOpen} onOpenChange={setDeleteOpen}>
          <Dialog.Trigger>
            <IconButton
              variant="soft"
              color="red"
              title={t("common.delete", "Delete")}
              aria-label={t("common.delete", "Delete")}
            >
              <Trash size="16" />
            </IconButton>
          </Dialog.Trigger>
          <Dialog.Content>
            <Dialog.Title>{t("common.delete")}</Dialog.Title>
            <Flex gap="2" justify="end" className="mt-4">
              <Dialog.Close>
                <Button
                  variant="soft"
                  color="gray"
                  type="button"
                  onClick={() => setDeleteOpen(false)}
                >
                  {t("common.cancel")}
                </Button>
              </Dialog.Close>
              <Button
                variant="solid"
                color="red"
                onClick={handleDelete}
                disabled={deleteLoading}
              >
                {t("common.delete")}
              </Button>
            </Flex>
          </Dialog.Content>
        </Dialog.Root>
      </TableCell>
    </TableRow>
  );
};
