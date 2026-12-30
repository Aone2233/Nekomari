import React, { useState } from "react";
import { useTranslation } from "react-i18next";
import { LocaleHint } from "@/components/LocaleHint";
import { formatTime } from "@/components/status/slaFormat";
import {
  Button,
  Flex,
  IconButton,
  TextArea,
  TextField,
} from "@radix-ui/themes";
import {
  Copy,
} from "lucide-react";
import { toast } from "sonner";
import { useNodeDetails } from "@/contexts/NodeDetailsContext";
import type { NodeDetail } from "@/contexts/NodeDetailsContext";
import {
  Drawer,
  DrawerClose,
  DrawerContent,
  DrawerDescription,
  DrawerFooter,
  DrawerHeader,
  DrawerTitle,
} from "@/components/ui/drawer";
import {
  SettingCardCollapse,
  SettingCardSelect,
  SettingCardShortTextInput,
  SettingCardSwitch,
} from "@/components/admin/SettingCard";
import { SelectOrInput } from "@/components/ui/select-or-input";
import Tips from "@/components/ui/tips";
import { IcmpCapabilityBadge } from "@/components/admin/IcmpCapabilityBadge";
import { useIsMobile } from "@/hooks/use-mobile";
import { formatBytes, stringToBytes } from "@/utils/unitHelper";
import { requireClientMutationSuccess } from "./mutationResult";
import { NodeToken } from "./NodeToken";

type FormProps = { node: NodeDetail; onSaved: () => void };

export function DetailsDrawer({ node, open, onOpenChange, returnFocus }: {
  node: NodeDetail; open: boolean; onOpenChange: (open: boolean) => void; returnFocus: () => void;
}) {
  const isMobile = useIsMobile();

  return (
    <Drawer direction={isMobile ? "bottom" : "right"} open={open} onOpenChange={onOpenChange} autoFocus>
      <DrawerContent onCloseAutoFocus={(event) => { event.preventDefault(); returnFocus(); }}>
        <MachineDetails node={node} />
      </DrawerContent>
    </Drawer>
  );
}

function MachineDetails({ node }: { node: NodeDetail }) {
  const { t } = useTranslation();
  return (
    <>
        <DrawerHeader className="gap-1">
          <DrawerTitle>{node.name}</DrawerTitle>
          <DrawerDescription>
            {t("admin.nodeDetail.machineDetail", "机器详细信息")}
          </DrawerDescription>
        </DrawerHeader>
        <div className="flex flex-col gap-4 overflow-y-auto px-4 text-sm">
          <form className="flex flex-col gap-4">
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div className="flex flex-col gap-3">
                <label htmlFor="detail-ip">
                  {t("admin.nodeDetail.ipAddress", "IP 地址")}
                </label>
                <div className="flex flex-col gap-1">
                  {node.ipv4 && (
                    <div className="flex items-center gap-1">
                      <span
                        id="detail-ipv4"
                        className="bg-muted px-3 py-2 rounded border flex-1 min-w-0 select-text"
                      >
                        {node.ipv4}
                      </span>
                      <IconButton
                        variant="ghost"
                        className="size-5"
                        type="button"
                        onClick={() => {
                          navigator.clipboard.writeText(node.ipv4!);
                        }}
                      >
                        <Copy size={16} />
                      </IconButton>
                    </div>
                  )}
                  {node.ipv6 && (
                    <div className="flex items-center gap-1">
                      <span
                        id="detail-ipv6"
                        className="bg-muted px-3 py-2 rounded border flex-1 min-w-0 select-text"
                      >
                        {node.ipv6}
                      </span>
                      <IconButton
                        variant="ghost"
                        className="size-5"
                        type="button"
                        onClick={() => {
                          navigator.clipboard.writeText(node.ipv6!);
                        }}
                      >
                        <Copy size={16} />
                      </IconButton>
                    </div>
                  )}
                </div>
              </div>
              <div className="flex flex-col gap-3">
                <label htmlFor="detail-version">
                  {t("admin.nodeDetail.clientVersion", "客户端版本")}
                </label>
                <span
                  id="detail-version"
                  className="bg-muted px-3 py-2 rounded border select-text"
                >
                  {node.version || (
                    <span className="text-muted-foreground">-</span>
                  )}
                </span>
                <IcmpCapabilityBadge capability={node.icmp_capability} />
              </div>
            </div>
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div className="flex flex-col gap-3">
                <label htmlFor="detail-os">
                  {t("admin.nodeDetail.os", "操作系统")}
                </label>
                <span
                  id="detail-os"
                  className="bg-muted px-3 py-2 rounded border select-text"
                >
                  {node.os || <span className="text-muted-foreground">-</span>}
                </span>
              </div>
              <div className="flex flex-col gap-3">
                <label htmlFor="detail-arch">
                  {t("admin.nodeDetail.arch", "架构")}
                </label>
                <span
                  id="detail-arch"
                  className="bg-muted px-3 py-2 rounded border select-text"
                >
                  {node.arch || (
                    <span className="text-muted-foreground">-</span>
                  )}
                </span>
              </div>
            </div>
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div className="flex flex-col gap-3">
                <label htmlFor="detail-cpu_name">
                  {t("admin.nodeDetail.cpu", "CPU")}
                </label>
                <span
                  id="detail-cpu_name"
                  className="bg-muted px-3 py-2 rounded border select-text"
                >
                  {node.cpu_name || (
                    <span className="text-muted-foreground">-</span>
                  )}
                </span>
              </div>
              <div className="flex flex-col gap-3">
                <label htmlFor="detail-cpu_cores">
                  {t("admin.nodeDetail.cpuCores", "CPU 核心数")}
                </label>
                <span
                  id="detail-cpu_cores"
                  className="bg-muted px-3 py-2 rounded border select-text"
                >
                  {node.cpu_cores?.toString() || (
                    <span className="text-muted-foreground">-</span>
                  )}
                </span>
              </div>
            </div>
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div className="flex flex-col gap-3">
                <label htmlFor="detail-mem_total">
                  {t("admin.nodeDetail.memTotal", "总内存 (Bytes)")}
                </label>
                <span
                  id="detail-mem_total"
                  className="bg-muted px-3 py-2 rounded border select-text"
                  title={
                    node.mem_total ? String(node.mem_total) + " Bytes" : "-"
                  }
                >
                  {formatBytes(node.mem_total)}
                </span>
              </div>
              <div className="flex flex-col gap-3">
                <label htmlFor="detail-disk_total">
                  {t("admin.nodeDetail.diskTotal", "总磁盘空间 (Bytes)")}
                </label>
                <span
                  id="detail-disk_total"
                  className="bg-muted px-3 py-2 rounded border select-text"
                  title={
                    node.disk_total ? String(node.disk_total) + " Bytes" : "-"
                  }
                >
                  {formatBytes(node.disk_total)}
                </span>
              </div>
            </div>
            <div className="flex flex-col gap-3">
              <label htmlFor="detail-gpu_name">
                {t("admin.nodeDetail.gpu", "GPU")}
              </label>
              <span
                id="detail-gpu_name"
                className="bg-muted px-3 py-2 rounded border select-text"
              >
                {node.gpu_name || (
                  <span className="text-muted-foreground">-</span>
                )}
              </span>
            </div>
            <div className="flex flex-col gap-3">
              <label htmlFor="detail-uuid">
                {t("admin.nodeDetail.uuid", "UUID")}
              </label>
              <span
                id="detail-uuid"
                className="bg-muted px-3 py-2 rounded border select-text"
              >
                {node.uuid || <span className="text-muted-foreground">-</span>}
              </span>
            </div>
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div className="flex flex-col gap-3">
                <label htmlFor="detail-createdAt">
                  {t("admin.nodeDetail.createdAt", "创建时间")}
                </label>
                <span
                  id="detail-createdAt"
                  className="bg-muted px-3 py-2 rounded border select-text"
                >
                  {node.created_at ? (
                    formatTime(node.created_at)
                  ) : (
                    <span className="text-muted-foreground">-</span>
                  )}
                </span>
              </div>
              <div className="flex flex-col gap-3">
                <label htmlFor="detail-updatedAt">
                  {t("admin.nodeDetail.updatedAt", "更新时间")}
                </label>
                <span
                  id="detail-updatedAt"
                  className="bg-muted px-3 py-2 rounded border select-text"
                >
                  {node.updated_at ? (
                    formatTime(node.updated_at)
                  ) : (
                    <span className="text-muted-foreground">-</span>
                  )}
                </span>
              </div>
            </div>
          </form>
        </div>
        <DrawerFooter>
          <DrawerClose asChild>
            <Button>{t("admin.nodeDetail.done", "完成")}</Button>
          </DrawerClose>
        </DrawerFooter>
    </>
  );
}

export function EditContent({ node, onSaved }: FormProps) {
  const { t } = useTranslation();
  const { refresh } = useNodeDetails();
  const nameRef = React.useRef<HTMLInputElement>(null);
  const groupRef = React.useRef<HTMLInputElement>(null);
  const tagsRef = React.useRef<HTMLInputElement>(null);
  const publicRemarkRef = React.useRef<HTMLTextAreaElement>(null);
  const privateRemarkRef = React.useRef<HTMLTextAreaElement>(null);
  const [hidden, setHidden] = useState(false);
  const [saving, setSaving] = useState(false);
  const [showToken, setShowToken] = useState(false);
  const [traffic_limit, setTrafficLimit] = useState(0);
  const [traffic_limit_type, setTrafficLimitType] = useState("sum");
  // 账期：面板是否定义这个节点的周期。默认 agent 表示面板不定义，由节点自己的
  // --month-rotate 决定——升级后所有节点都在这个值上，行为不变。
  const [cycleMode, setCycleMode] = useState<
    "agent" | "monthly" | "fixed_days" | "manual"
  >("agent");
  const [cycleResetDay, setCycleResetDay] = useState("");
  const [cycleResetTime, setCycleResetTime] = useState("");
  const [cycleIntervalDays, setCycleIntervalDays] = useState("");
  const [cycleAnchor, setCycleAnchor] = useState("");
  const [cycleTimezone, setCycleTimezone] = useState("");
  const cycleSnapshot = [
    node.cycle_mode ?? "agent",
    node.cycle_reset_day ?? 0,
    node.cycle_reset_time ?? "",
    node.cycle_interval_days ?? 0,
    node.cycle_anchor_at ?? "",
    node.cycle_timezone ?? "",
  ].join("|");
  const [syncedCycle, setSyncedCycle] = useState<string | null>(null);
  // 编辑态由 node 派生：node 的对应字段变化时在渲染期间同步一次，
  // 避免在 effect 中同步 setState（同一渲染批次内完成，不再多画一帧旧值）。
  // 哨兵必须从 null 起步：下面三个 state 的初值是 false/0/"sum" 而非 node 的字段值，
  // 所以原 effect 在挂载时那次运行是有实际写入的，不能被跳过。
  const [syncedNode, setSyncedNode] = useState<{
    hidden: boolean;
    traffic_limit: number;
    traffic_limit_type: string;
  } | null>(null);

  if (
    syncedNode === null ||
    syncedNode.hidden !== node.hidden ||
    syncedNode.traffic_limit !== node.traffic_limit ||
    syncedNode.traffic_limit_type !== node.traffic_limit_type
  ) {
    setSyncedNode({
      hidden: node.hidden,
      traffic_limit: node.traffic_limit,
      traffic_limit_type: node.traffic_limit_type,
    });
    setHidden(node.hidden);
    setTrafficLimit(node.traffic_limit || 0);
    setTrafficLimitType(node.traffic_limit_type || "sum");
  }

  // 账期用一个快照串比较：六个字段要么一起同步、要么一起不同步，
  // 拆成六个比较会把"运营商改了时区但没改日期"这种半更新当成没变化。
  if (syncedCycle !== cycleSnapshot) {
    setSyncedCycle(cycleSnapshot);
    setCycleMode(node.cycle_mode ?? "agent");
    setCycleResetDay(node.cycle_reset_day ? String(node.cycle_reset_day) : "");
    setCycleResetTime(node.cycle_reset_time ?? "");
    setCycleIntervalDays(
      node.cycle_interval_days ? String(node.cycle_interval_days) : ""
    );
    setCycleAnchor(node.cycle_anchor_at ?? "");
    setCycleTimezone(node.cycle_timezone ?? "");
  }

  const save = async () => {
    try {
      setSaving(true);
      const response = await fetch(`/api/admin/client/${node.uuid}/edit`, {
        method: "POST",
        body: JSON.stringify({
          name: nameRef.current?.value,
          remark: privateRemarkRef.current?.value,
          public_remark: publicRemarkRef.current?.value,
          group: groupRef.current?.value,
          tags: tagsRef.current?.value,
          hidden,
          traffic_limit,
          traffic_limit_type,
          cycle_mode: cycleMode,
          // 空串按 0/null 送：服务端按"更新叠加到已存行"校验合并后的配置，
          // 所以只改模式时其余字段原样带回去不会清掉它们（agent 模式下更是全部忽略）。
          cycle_reset_day: Number(cycleResetDay || 0),
          cycle_reset_time: cycleResetTime,
          cycle_interval_days: Number(cycleIntervalDays || 0),
          cycle_anchor_at: cycleAnchor || null,
          cycle_timezone: cycleTimezone,
        }),
        headers: {
          "Content-Type": "application/json",
        },
      });
      await requireClientMutationSuccess(response);
      refresh();
      onSaved();
      toast.success(t("admin.nodeEdit.saveSuccess", "保存成功"));
    } catch (error) {
      toast.error(
        `${t("common.error", "Error")}: ${error instanceof Error ? error.message : String(error)}`
      );
    } finally {
      setSaving(false);
    }
  };
  return (
      <>
        <div className="flex flex-col gap-4">
          <div>
            <label className="block mb-1 text-sm font-medium text-muted-foreground">
              {t("admin.nodeEdit.name", "名称")}
            </label>
            <TextField.Root
              defaultValue={node.name}
              placeholder={t("admin.nodeEdit.namePlaceholder", "请输入名称")}
              ref={nameRef}
            />
          </div>
          <div>
            <label className="block mb-1 text-sm font-medium text-muted-foreground">
              {t("admin.nodeEdit.token", "Token 令牌")}
            </label>
            {showToken ? (
              <NodeToken uuid={node.uuid} autoFocus>
                {(token) => (
                  <TextField.Root value={token} aria-label={t("admin.nodeEdit.token")} readOnly autoFocus />
                )}
              </NodeToken>
            ) : (
              <Button variant="soft" onClick={() => setShowToken(true)}>
                {t("admin.nodeEdit.showToken")}
              </Button>
            )}
          </div>
          <div>
            <label className="mb-1 text-sm font-medium text-muted-foreground flex items-center">
              {t("common.tags")}
              <label className="text-muted-foreground ml-1 text-xs self-end">
                {t("common.tagsDescription")}
              </label>
              <Tips>
                <LocaleHint text={t("common.tagsTips")} />
              </Tips>
            </label>
            <TextField.Root defaultValue={node.tags} ref={tagsRef} />
          </div>
          <div>
            <label className="block mb-1 text-sm font-medium text-muted-foreground">
              {t("common.group")}
            </label>
            <TextField.Root defaultValue={node.group} ref={groupRef} />
          </div>
          <div>
            <label className="block mb-1 text-sm font-medium text-muted-foreground">
              {t("admin.nodeEdit.remark", "私有备注")}
            </label>
            <TextArea
              defaultValue={node.remark}
              ref={privateRemarkRef}
              resize={"vertical"}
              placeholder={t(
                "admin.nodeEdit.remarkPlaceholder",
                "请输入私有备注"
              )}
            />
          </div>
          <div>
            <label className="block mb-1 text-sm font-medium text-muted-foreground">
              {t("admin.nodeEdit.publicRemark", "公开备注")}
            </label>
            <TextArea
              defaultValue={node.public_remark}
              resize={"vertical"}
              placeholder={t(
                "admin.nodeEdit.publicRemarkPlaceholder",
                "请输入公开备注"
              )}
              ref={publicRemarkRef}
            />
          </div>
          <div>
            <SettingCardSwitch
              title={t("admin.nodeEdit.hidden")}
              description={t("admin.nodeEdit.hidden_description")}
              defaultChecked={hidden}
              onChange={setHidden}
            />
          </div>
          <SettingCardCollapse title={t("admin.nodeEdit.trafficLimit")}>
            <SettingCardSelect
              bordless
              title={t("admin.nodeEdit.trafficLimitType")}
              defaultValue={node.traffic_limit_type || "max"}
              options={[
                {
                  label: t("admin.nodeEdit.trafficLimitType_sum"),
                  value: "sum",
                },
                {
                  label: t("admin.nodeEdit.trafficLimitType_max"),
                  value: "max",
                },
                {
                  label: t("admin.nodeEdit.trafficLimitType_min"),
                  value: "min",
                },
                {
                  label: t("admin.nodeEdit.trafficLimitType_up"),
                  value: "up",
                },
                {
                  label: t("admin.nodeEdit.trafficLimitType_down"),
                  value: "down",
                },
              ]}
              OnSave={(value) => {
                setTrafficLimitType(value);
              }}
            />
            <SettingCardShortTextInput
              bordless
              title={t("admin.nodeEdit.trafficLimit")}
              description={t("admin.nodeEdit.trafficLimit_description")}
              defaultValue={formatBytes(traffic_limit || 0)}
              showSaveButton={false}
              onChange={(e) => {
                setTrafficLimit(stringToBytes(e.currentTarget.value));
              }}
              onBlur={(e) => {
                e.currentTarget.value = formatBytes(traffic_limit);
              }}
            ></SettingCardShortTextInput>
          </SettingCardCollapse>
          <SettingCardCollapse title={t("admin.nodeEdit.cycle")}>
            <SettingCardSelect
              bordless
              title={t("admin.nodeEdit.cycleMode")}
              defaultValue={node.cycle_mode || "agent"}
              options={[
                {
                  label: t("admin.nodeEdit.cycleMode_agent"),
                  value: "agent",
                },
                {
                  label: t("admin.nodeEdit.cycleMode_monthly"),
                  value: "monthly",
                },
                {
                  label: t("admin.nodeEdit.cycleMode_fixed_days"),
                  value: "fixed_days",
                },
                {
                  label: t("admin.nodeEdit.cycleMode_manual"),
                  value: "manual",
                },
              ]}
              OnSave={(value) => {
                setCycleMode(
                  value as "agent" | "monthly" | "fixed_days" | "manual"
                );
              }}
            />
            {cycleMode !== "agent" && (
              <>
                {cycleMode === "monthly" && (
                  <>
                    <SettingCardShortTextInput
                      bordless
                      title={t("admin.nodeEdit.cycleResetDay")}
                      defaultValue={node.cycle_reset_day?.toString() ?? ""}
                      placeholder="1-31"
                      showSaveButton={false}
                      onChange={(e) => setCycleResetDay(e.currentTarget.value)}
                    />
                    <SettingCardShortTextInput
                      bordless
                      title={t("admin.nodeEdit.cycleResetTime")}
                      defaultValue={node.cycle_reset_time ?? ""}
                      placeholder="HH:MM:SS"
                      showSaveButton={false}
                      onChange={(e) => setCycleResetTime(e.currentTarget.value)}
                    />
                  </>
                )}
                {(cycleMode === "fixed_days" || cycleMode === "manual") && (
                  <>
                    <SettingCardShortTextInput
                      bordless
                      title={t("admin.nodeEdit.cycleIntervalDays")}
                      defaultValue={
                        node.cycle_interval_days?.toString() ?? ""
                      }
                      placeholder="30"
                      showSaveButton={false}
                      onChange={(e) =>
                        setCycleIntervalDays(e.currentTarget.value)
                      }
                    />
                    <SettingCardShortTextInput
                      bordless
                      title={t("admin.nodeEdit.cycleAnchor")}
                      defaultValue={node.cycle_anchor_at ?? ""}
                      placeholder="2026-12-12T00:00:00Z"
                      showSaveButton={false}
                      onChange={(e) => setCycleAnchor(e.currentTarget.value)}
                    />
                  </>
                )}
                <SettingCardShortTextInput
                  bordless
                  title={t("admin.nodeEdit.cycleTimezone")}
                  defaultValue={node.cycle_timezone ?? ""}
                  placeholder="Europe/Berlin"
                  showSaveButton={false}
                  onChange={(e) => setCycleTimezone(e.currentTarget.value)}
                />
              </>
            )}
          </SettingCardCollapse>
        </div>
        <Flex gap="2" justify={"end"} className="mt-4">
          <Button
            type="submit"
            className="w-full"
            disabled={saving}
            onClick={save}
          >
            {saving
              ? t("admin.nodeEdit.waiting", "等待...")
              : t("common.save", "保存")}
          </Button>
        </Flex>
      </>
  );
}

export function BillingContent({ node, onSaved }: FormProps) {
  const { t } = useTranslation();
  const { refresh } = useNodeDetails();
  const [saving, setSaving] = useState(false);
  const [billingCycle, setBillingCycle] = React.useState<string>(
    node.billing_cycle.toString()
  );
  const [autoRenewal, setAutoRenewal] = React.useState<boolean>(
    node.auto_renewal || false
  );
  const [currency, setCurrency] = React.useState<string>(node.currency || "$");

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      setSaving(true);
      const formData = new FormData(e.target as HTMLFormElement);
      const priceValue = (formData.get("price") as string) || "0";

      const price = parseFloat(priceValue);

      if (isNaN(price) || (price < 0 && price !== -1)) {
        toast.error(t("admin.nodeTable.invalidPrice"));
        return;
      }
      const billingCycleValue = parseInt(
        (formData.get("billingCycle") as string) || "30"
      );
      const expiredAtValue = (formData.get("expiredAt") as string) || "";
      const expiredAt = expiredAtValue
        ? new Date(`${expiredAtValue}T00:00:00Z`).toISOString()
        : null;
      const currencyValue = (formData.get("currency") as string) || "$";

      const response = await fetch(`/api/admin/client/${node.uuid}/edit`, {
        method: "POST",
        body: JSON.stringify({
          price,
          billing_cycle: billingCycleValue,
          expired_at: expiredAt,
          currency: currencyValue,
          auto_renewal: autoRenewal,
        }),
        headers: {
          "Content-Type": "application/json",
        },
      });
      await requireClientMutationSuccess(response);
      refresh();
      onSaved();
    } catch (error) {
      toast.error("Failed to save billing information:" + error);
    } finally {
      setSaving(false);
    }
  };

  return (
        <form onSubmit={handleSave}>
          <Flex direction="column" gap="2">
            <label className="font-bold">
              <label>{t("admin.nodeTable.price")}</label>
              <label className="text-muted-foreground text-sm ml-1 font-medium">
                {t("admin.nodeTable.priceTips")}
              </label>
            </label>
            <TextField.Root name="price" defaultValue={node.price} />

            <label className="font-bold">
              <label>{t("admin.nodeTable.currency", "货币")}</label>
              <label className="text-muted-foreground text-sm ml-1 font-medium">
                {t("admin.nodeTable.currencyTips")}
              </label>
            </label>
            <TextField.Root
              name="currency"
              defaultValue={currency}
              onChange={(e) => setCurrency(e.target.value)}
            />

            <label className="font-bold flex items-center gap-1">
              {t("admin.nodeTable.billingCycle")}
              <Tips><LocaleHint text={t("admin.nodeTable.billingCycleTips")} /></Tips>
            </label>
            <SelectOrInput
            options={[
              { label: t("common.monthly"), value: "30" },
              { label: t("common.quarterly"), value: "92" },
              { label: t("common.semi_annual"), value: "184" },
              { label: t("common.annual"), value: "365" },
              { label: t("common.biennial"), value: "730" },
              { label: t("common.triennial"), value: "1095" },
              { label: t("common.quinquennial"), value: "1825" },
              { label: t("common.once"), value: "-1" },
            ]}
            type="number"
            name="billingCycle"
            value={billingCycle === "0" ? "" : billingCycle}
            onChange={setBillingCycle}
          />

            <Flex gap="2" align="center">
              <label className="font-bold">
                {t("admin.nodeTable.expiredAt")}
              </label>
            </Flex>
            <TextField.Root
              name="expiredAt"
              defaultValue={
                node.expired_at
                  ? new Date(node.expired_at).toISOString().slice(0, 10)
                  : "0001-01-01"
              }
              type="date"
            >
              <TextField.Slot side="right">
                <Button
                  type="button"
                  variant="ghost"
                  onClick={() => {
                    const dateInput = document.querySelector(
                      'input[name="expiredAt"]'
                    ) as HTMLInputElement;
                    if (dateInput) {
                      const futureDate = new Date();
                      futureDate.setFullYear(futureDate.getFullYear() + 200);
                      dateInput.value = futureDate.toISOString().slice(0, 10);
                    }
                  }}
                >
                  {t("admin.nodeTable.setToLongTerm", "设置为长期")}
                </Button>
              </TextField.Slot>
            </TextField.Root>
            <Flex gap="2" align="center"></Flex>
            <SettingCardSwitch
              title={t("admin.nodeTable.autoRenewal")}
              description={t("admin.nodeTable.autoRenewalDescription")}
              defaultChecked={node.auto_renewal || false}
              onChange={setAutoRenewal}
            />
            <Button type="submit" disabled={saving}>
              {t("common.save")}
            </Button>
          </Flex>
        </form>
  );
}
