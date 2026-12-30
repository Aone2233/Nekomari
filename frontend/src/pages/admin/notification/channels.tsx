import { useTranslation } from "react-i18next";
import { Text } from "@radix-ui/themes";
import { updateSettingsWithToast, useSettings } from "@/lib/api";
import {
  SettingCardButton,
  SettingCardLabel,
  SettingCardLongTextInput,
  SettingCardSelect,
  SettingCardSwitch,
} from "@/components/admin/SettingCard";
import { toast } from "sonner";
import Loading from "@/components/loading";
import React from "react";
import { renderProviderInputs } from "@/utils/renderProviders";
import { SquareArrowOutUpRight } from "lucide-react";
import { Link } from "react-router-dom";
import ConfigFormTabs, { type ConfigFormItem } from "@/components/admin/ConfigFormTabs";
import { useRPC2Call } from "@/contexts/RPC2Context";
import { resolveI18nText } from "@/utils/i18nText";
import { isApiSuccess } from "@/lib/apiResponse";

// Several marketplace manifests mark credentials as ordinary strings.
const notificationSecretKeys = new Set(["password", "token", "bot_token", "device_key", "api_url"]);

type PluginChoices = Record<string, { name?: any; data?: ConfigFormItem[]; run_html?: boolean }>;

const NotificationSettings = () => {
  const { t, i18n } = useTranslation();
  const { call } = useRPC2Call();
  const [pluginChoices, setPluginChoices] = React.useState<PluginChoices>({});
  const [pluginValues, setPluginValues] = React.useState<Record<string, any>>({});
  const { settings, loading, error } = useSettings();
  const [messageDefs, setMessageDefs] = React.useState<any>({});
  const [messageList, setMessageList] = React.useState<string[]>([]);
  const [currentMessageSender, setCurrentMessageSender] = React.useState<string>("");
  const [messageValues, setMessageValues] = React.useState<any>({});
  const [messageLoading, setMessageLoading] = React.useState(false);
  const [messageError, setMessageError] = React.useState("");

  // 两个拉取 effect 在发起请求前会同步 setMessageLoading(true)。改为在渲染期间按
  // 各自 effect 的完整依赖集做守卫式同步：守卫的项与 effect 的依赖一一对应（含 t，
  // 语言切换时 useTranslation 会给出新的 t 引用，两个 effect 都会重跑并重新拉取，
  // 原代码在那时会重新置 loading），所以「依赖变化 → 置 loading」与原 effect 完全
  // 同步，而 effect 体内不再有同步 setState。
  // 哨兵从 null 起步，因为挂载时 effect 的那次调用可能不是空操作（settings 已经
  // 加载完、notification_method 指向某个 sender 时，第一个 effect 会真的发请求并
  // 把 loading 置为 true），用当前值初始化会让守卫在首帧为 false 而丢掉这次写入。
  const [syncedMessageInputs, setSyncedMessageInputs] = React.useState<{
    loading: boolean;
    method: string | undefined;
    t: typeof t;
  } | null>(null);
  if (
    syncedMessageInputs === null ||
    syncedMessageInputs.loading !== loading ||
    syncedMessageInputs.method !== settings.notification_method ||
    syncedMessageInputs.t !== t
  ) {
    setSyncedMessageInputs({ loading, method: settings.notification_method, t });
    if (!loading) {
      setMessageLoading(true);
    }
  }

  // 第二个 effect 的依赖（currentMessageSender, t）单独守卫：sender 由第一个 effect
  // 的响应写入，届时上面那个守卫不会触发。同样从 null 起步，使挂载时也按原 effect
  // 执行一次（sender 为空时原 effect 直接 return，不改状态）。
  const [syncedMessageSender, setSyncedMessageSender] = React.useState<{
    sender: string;
    t: typeof t;
  } | null>(null);
  if (
    syncedMessageSender === null ||
    syncedMessageSender.sender !== currentMessageSender ||
    syncedMessageSender.t !== t
  ) {
    setSyncedMessageSender({ sender: currentMessageSender, t });
    if (currentMessageSender && currentMessageSender !== "none" && (pluginChoices[currentMessageSender] || messageDefs[currentMessageSender])) {
      setMessageLoading(true);
    }
  }

  React.useEffect(() => {
    let active = true;
    void call<any, PluginChoices>("admin:listPluginNotificationChoices")
      .then((choices) => { if (active) setPluginChoices(choices); })
      .catch(() => { if (active) setPluginChoices({}); });
    return () => { active = false; };
  }, [call]);

  // 拉取所有 message sender 及字段定义
  React.useEffect(() => {
    if (loading) return;
    let active = true;
    fetch("/api/admin/settings/message-sender")
      .then(async (res) => ({ res, data: await res.json().catch(() => null) }))
      .then(({ res, data }) => {
        if (!active) return;
        if (isApiSuccess(res, data) && data.data) {
          setMessageDefs(data.data);
          const senders = [...Object.keys(data.data), ...Object.keys(pluginChoices)];
          if (settings.notification_method && !senders.includes(settings.notification_method)) senders.push(settings.notification_method);
          setMessageList(senders);
          const initialSender =
            settings.notification_method && senders.includes(settings.notification_method)
              ? settings.notification_method
              : "";
          setCurrentMessageSender(initialSender);
        } else {
          setMessageError(data?.message || t("settings.notification.provider_fetch_failed"));
        }
      })
      .catch(() => { if (active) setMessageError(t("settings.notification.provider_fetch_failed")); })
      .finally(() => { if (active) setMessageLoading(false); });
    return () => { active = false; };
  }, [loading, settings.notification_method, t, pluginChoices]);

  // 拉取当前 message sender 的设置（loading 由上面的渲染期守卫置位）
  React.useEffect(() => {
    if (!currentMessageSender || currentMessageSender === "none" || (!currentMessageSender.startsWith("plugin:") && !messageDefs[currentMessageSender])) return;
    let active = true;
    if (currentMessageSender.startsWith("plugin:")) {
      if (!pluginChoices[currentMessageSender]) return () => { active = false; };
      const id = currentMessageSender.slice(currentMessageSender.indexOf(":", 7) + 1);
      void call<any, {data: Record<string, any>}>("admin:getNotificationChannelConfiguration", { id })
        .then((result) => { if (active) setPluginValues(result.data || {}); })
        .catch(() => { if (active) setMessageError(t("settings.notification.provider_settings_fetch_failed")); })
        .finally(() => { if (active) setMessageLoading(false); });
      return () => { active = false; };
    }
    fetch(`/api/admin/settings/message-sender?provider=${currentMessageSender}`)
      .then(async (res) => ({ res, data: await res.json().catch(() => null) }))
      .then(({ res, data }) => {
        if (!active) return;
        if (isApiSuccess(res, data) && data.data) {
          try {
            setMessageValues(JSON.parse((data.data as { addition?: string }).addition || "{}"));
          } catch {
            setMessageValues({});
          }
        } else {
          setMessageError(data?.message || t("settings.notification.provider_settings_fetch_failed"));
        }
      })
      .catch(() => { if (active) setMessageError(t("settings.notification.provider_settings_fetch_failed")); })
      .finally(() => { if (active) setMessageLoading(false); });
    return () => { active = false; };
  }, [currentMessageSender, t, call, pluginChoices, messageDefs]);

  // 处理保存
  const handleMessageSave = async (values: any) => {
    setMessageLoading(true);
    setMessageError("");
    const body = {
      name: currentMessageSender,
      addition: JSON.stringify(values),
    };
    try {
      const res = await fetch("/api/admin/settings/message-sender", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      });
      const data = await res.json().catch(() => null);
      if (!isApiSuccess(res, data)) {
        throw new Error(data?.message || t("common.error"));
      } else {
        setMessageValues(values);
      }
      toast.success(t("common.success"));
    } catch (error) {
      toast.error(error instanceof Error ? error.message : String(error));
    }
    setMessageLoading(false);
  };
  if (loading || (!messageLoading && messageList.length === 0 && !messageError)) {
    return <Loading />;
  }
  if (error) {
    return <Text color="red">{error}</Text>;
  }
  if (messageError) {
    return <Text color="red">{messageError}</Text>;
  }

  return (
    <>
      <SettingCardLabel>{t("settings.notification.title")}</SettingCardLabel>
      <SettingCardSwitch
        title={t("settings.notification.enable")}
        description={t("settings.notification.enable_description")}
        defaultChecked={settings.notification_enabled}
        onChange={async (checked) => {
          await updateSettingsWithToast({ notification_enabled: checked }, t);
        }}
        className="km-page-admin-settings-notification km-setting-card"
      />
      <SettingCardLongTextInput
        title={t("settings.notification.template")}
        description={t("settings.notification.template_description")}
        defaultValue={settings.notification_template}
        OnSave={
          async (value) => {
            await updateSettingsWithToast({ notification_template: value }, t);
          }}
      />
      <SettingCardSelect
        title={t("settings.notification.method")}
        description={t("settings.notification.method_description")}
        options={messageList.map((sender) => ({ value: sender, label: pluginChoices[sender] ? (resolveI18nText(pluginChoices[sender].name, i18n.language) || sender) + " (Plugin)" : sender }))}
        value={currentMessageSender}
        OnSave={async (val: string) => {
          if (val === currentMessageSender) return;
          await updateSettingsWithToast({ notification_method: val }, t);
          setCurrentMessageSender(val);
        }}
      />
      {messageLoading ? <Loading /> : currentMessageSender.startsWith("plugin:") && pluginChoices[currentMessageSender] ? <ConfigFormTabs
        items={pluginChoices[currentMessageSender].data || []}
        runHtml={pluginChoices[currentMessageSender].run_html === true}
        secretKeys={notificationSecretKeys}
        values={pluginValues}
        onValueChange={(key, value) => setPluginValues((old) => ({ ...old, [key]: value }))}
        resolveText={(value) => resolveI18nText(value, i18n.language)}
        footer={<SettingCardButton title={t("settings.notification.provider_fields")} onClick={async () => {
          try {
            const id = currentMessageSender.slice(currentMessageSender.indexOf(":", 7) + 1);
            await call("admin:setNotificationChannelConfiguration", { id, data: pluginValues });
            toast.success(t("common.success"));
          } catch (error) { toast.error(error instanceof Error ? error.message : String(error)); }
        }}>{t("common.save")}</SettingCardButton>}
      /> : renderProviderInputs({
        currentProvider: currentMessageSender,
        providerDefs: messageDefs,
        providerValues: messageValues,
        translationPrefix: `settings.notification.${currentMessageSender}`,
        title: t("settings.notification.provider_fields"),
        description: t("settings.notification.provider_fields_description"),
        setProviderValues: setMessageValues,
        handleSave: handleMessageSave,
        t,
      })}
      <SettingCardButton
        title={t("settings.notification.test_title")}
        description={t("settings.notification.test_description")}
        onClick={async () => {
          try {
            const res = await fetch("/api/admin/test/sendMessage", {
              method: "POST",
            });
            let data;
            try {
              data = await res.json();
            } catch {
              toast.error(t("common.error"));
              return;
            }
            if (data && data.message && data.code !== 200) {
              toast.error(data.message);
              return;
            }
            toast.success(t("common.success"));
          } catch (error) {
            toast.error(
              t("common.error") +
              ": " +
              (error instanceof Error ? error.message : String(error))
            );
          }
        }}
        className="km-setting-card"
      >
        GO
      </SettingCardButton>
      <label className="text-muted-foreground text-sm flex flex-row items-center gap-1">
        {t("settings.notification.moved")}
        <Link
          to="/admin/notification/general"
        >
          <SquareArrowOutUpRight size={16} />
        </Link>
      </label>
    </>
  );
};

export default NotificationSettings;
