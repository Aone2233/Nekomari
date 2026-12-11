import Loading from "@/components/loading";
import NodeSelectorDialog from "@/components/NodeSelectorDialog";
import { useNodeDetails } from "@/contexts/NodeDetailsContext";
import { NodeDetailsProvider } from "@/contexts/NodeDetailsProvider";
import { usePingTask, type PingTask } from "@/contexts/PingTaskContext";
import { PingTaskProvider } from "@/contexts/PingTaskProvider";
import {
  Box,
  Button,
  Callout,
  Checkbox,
  Dialog,
  Flex,
  Select,
  Tabs,
  TextField,
} from "@radix-ui/themes";
import React from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { TaskView } from "./pingTask_Task";
import { ServerView } from "./pingTask_Server";
import { ApiResponseError, requireApiSuccess } from "@/lib/apiResponse";

const PingTask = () => {
  return (
    <PingTaskProvider>
      <NodeDetailsProvider>
        <InnerLayout />
      </NodeDetailsProvider>
    </PingTaskProvider>
  );
};

const InnerLayout = () => {
  const { pingTasks, isLoading, error, schedulePending } = usePingTask();
  const { isLoading: nodeDetailLoading, error: nodeDetailError } =
    useNodeDetails();
  const { t } = useTranslation();

  if (isLoading || nodeDetailLoading) {
    return <Loading />;
  }
  if (error || nodeDetailError) {
    return <div>{error || nodeDetailError}</div>;
  }
  return (
    <Flex direction="column" gap="4" className="km-page-admin-pingtask p-4">
      <div className="flex justify-between items-center">
        <label className="text-2xl font-bold">{t("ping.title")}</label>
        <AddButton pinnedFamilyAvailable />
      </div>
      {schedulePending === true && <Callout.Root color="red" role="alert"><Callout.Text>{t("ping.schedule_pending")}</Callout.Text></Callout.Root>}
      {schedulePending === null && <Callout.Root color="amber" role="status"><Callout.Text>{t("ping.schedule_unknown")}</Callout.Text></Callout.Root>}
      <Tabs.Root defaultValue="task" className="km-pingtask-nav">
        <Tabs.List>
          <Tabs.Trigger value="task">{t("ping.task_view")}</Tabs.Trigger>
          <Tabs.Trigger value="server">{t("ping.server_view")}</Tabs.Trigger>
        </Tabs.List>
        <Box pt="3">
          <Tabs.Content value="task" className="km-pingtask-view">
            <TaskView pingTasks={pingTasks ?? []} />
          </Tabs.Content>
          <Tabs.Content value="server" className="km-pingtask-view">
            <ServerView pingTasks={pingTasks ?? []} />
          </Tabs.Content>
        </Box>
      </Tabs.Root>
    </Flex>
  );
};

export const AddButton: React.FC<{ pinnedFamilyAvailable?: boolean }> = ({ pinnedFamilyAvailable = false }) => {
  const { t } = useTranslation();
  const [isOpen, setIsOpen] = React.useState(false);
  const [selected, setSelected] = React.useState<string[]>([]);
  const [defaultOn, setDefaultOn] = React.useState(false);
  const { refresh } = usePingTask();
  const [selectedType, setSelectedType] = React.useState<
    "icmp" | "tcp" | "http" | "auto" | "dual"
  >("icmp");
  const [targetFamily, setTargetFamily] = React.useState<"legacy" | "ipv4" | "ipv6">("legacy");
  const [saving, setSaving] = React.useState(false);
  const handleSubmit = (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (!defaultOn && selected.length === 0) {
      toast.error(t("ping.default_on_description"));
      return;
    }
    const payload = {
      name: e.currentTarget.ping_name.value,
      type: selectedType,
      target: e.currentTarget.ping_target.value,
      reference: e.currentTarget.ping_reference?.value || "",
      default_on: defaultOn,
      clients: selected,
      interval: parseInt(e.currentTarget.interval.value, 10),
      ...(targetFamily === "legacy" ? {
        probe_attempts: 3,
        probe_spacing_ms: 200,
        http_mode: "legacy",
        http_probe_method: "",
        http_expected_status: "200-399",
        ip_version_preference: "auto",
      } : {}),
      ...(pinnedFamilyAvailable && targetFamily !== "legacy" ? { target_family: targetFamily } : {}),
    };
    setSaving(true);
    fetch("/api/admin/ping/add", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
      },
      body: JSON.stringify(payload),
    })
      .then((response) => requireApiSuccess(response, t("common.error")))
      .then(() => {
        setIsOpen(false);
        setSelected([]);
        setDefaultOn(false);
        setSelectedType("icmp");
        setTargetFamily("legacy");
        toast.success(t("common.success"));
        refresh();
      })
      .catch((error) => {
        console.error("Error adding ping task:", error);
        if (error instanceof ApiResponseError && error.committed) {
          setIsOpen(false);
          setSelected([]);
          setDefaultOn(false);
          setSelectedType("icmp");
          setTargetFamily("legacy");
          refresh();
          toast.error(error.taskId ? `${error.message} (ID: ${error.taskId})` : error.message, { duration: 15000 });
        } else {
          toast.error(error.message);
        }
      })
      .finally(() => {
        setSaving(false);
      });
  };
  return (
    <Dialog.Root open={isOpen} onOpenChange={setIsOpen}>
      <Dialog.Trigger>
        <Button>{t("common.add")}</Button>
      </Dialog.Trigger>
      <Dialog.Content>
        <Dialog.Title>{t("common.add")}</Dialog.Title>
        <form onSubmit={handleSubmit}>
          <Flex direction="column" justify="end" gap="2" className="font-bold">
            <label htmlFor="ping_name">{t("common.name")}</label>
            <TextField.Root id="ping_name" name="ping_name" />
            <label htmlFor="type">{t("common.type")}</label>
            <Select.Root
              value={selectedType}
              onValueChange={(value) =>
                setSelectedType(value as "icmp" | "tcp" | "http" | "auto" | "dual")
              }
            >
              <Select.Trigger id="type" name="type" />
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
            <label htmlFor="ping_target">{t("ping.target")}</label>
            <TextField.Root
              id="ping_target"
              name="ping_target"
              placeholder="1.1.1.1 | 1.1.1.1:80 | https://1.1.1.1"
            />
            {pinnedFamilyAvailable && (
              <>
                <label htmlFor="target_family">{t("ping.target_family")}</label>
                <Select.Root value={targetFamily} onValueChange={(value) => setTargetFamily(value as "legacy" | "ipv4" | "ipv6")}>
                  <Select.Trigger id="target_family" />
                  <Select.Content>
                    <Select.Item value="legacy">{t("ping.family_legacy")}</Select.Item>
                    <Select.Item value="ipv4">IPv4</Select.Item>
                    <Select.Item value="ipv6">IPv6</Select.Item>
                  </Select.Content>
                </Select.Root>
                <label className="text-sm font-normal text-gray-500">{t("ping.family_hint")}</label>
              </>
            )}
            <label htmlFor="ping_reference">
              {t("ping.reference", "Reference target (optional)")}
            </label>
            <TextField.Root
              id="ping_reference"
              name="ping_reference"
              placeholder={t(
                "ping.reference_placeholder",
                "e.g. your gateway — probed alongside the target",
              )}
            />
            <label className="text-sm font-normal text-gray-500">
              {t(
                "ping.reference_hint",
                "When set, the agent probes this too in the same cycle and reports it as role=reference. Compare the two series: if both degrade together the problem is local or upstream of both; if only the target degrades, the problem is on the target's path.",
              )}
            </label>
            <label htmlFor="ping_server">{t("common.server")}</label>
            <div className="flex flex-col gap-2">
              <div className="flex items-center justify-start gap-2">
                <NodeSelectorDialog value={selected} onChange={setSelected} />
                <label className="text-md font-normal">
                  {t("common.selected", { count: selected.length })}
                </label>
              </div>
              <label className="flex min-h-10 items-center gap-2 text-sm font-normal">
                <Checkbox
                  checked={defaultOn}
                  onCheckedChange={(checked) => setDefaultOn(!!checked)}
                />
                <span>{t("ping.default_on")}</span>
              </label>
              <label className="text-sm font-normal text-gray-500">
                {t("ping.default_on_description")}
              </label>
            </div>
            <label htmlFor="interval">
              {t("ping.interval")} ({t("time.second")})
            </label>
            <TextField.Root
              id="interval"
              name="interval"
              defaultValue={60}
              type="number"
              placeholder="60"
            />
            <div className="flex justify-end gap-2">
              <Dialog.Close>
                <Button variant="soft">{t("common.close")}</Button>
              </Dialog.Close>
              <Button disabled={saving} type="submit">
                {t("common.add")}
              </Button>
            </div>
          </Flex>
        </form>
      </Dialog.Content>
    </Dialog.Root>
  );
};

export default PingTask;
