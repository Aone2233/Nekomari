import {
  SettingCardLabel,
  SettingCardSelect,
  SettingCardSwitch,
} from "@/components/admin/SettingCard";
import { updateSettingsWithToast, useSettings } from "@/lib/api";
import { Text } from "@radix-ui/themes";
import { useTranslation } from "react-i18next";
import Loading from "@/components/loading";
import React from "react";
import { renderProviderInputs } from "@/utils/renderProviders";
import APIKeysCard from "@/components/admin/APIKeysCard";
import { isApiSuccess } from "@/lib/apiResponse";

export default function SignOnSettings() {
  const { t } = useTranslation();
  const { settings, loading, error } = useSettings();
  const [providerDefs, setProviderDefs] = React.useState<any>({});
  const [providerList, setProviderList] = React.useState<string[]>([]);
  const [currentProvider, setCurrentProvider] = React.useState<string>("");
  const [providerValues, setProviderValues] = React.useState<any>({});
  const [providerLoading, setProviderLoading] = React.useState(false);
  const [providerError, setProviderError] = React.useState("");
  const [syncedProviderDefsKey, setSyncedProviderDefsKey] = React.useState<
    [string, unknown] | null | undefined
  >(undefined);
  const [syncedProviderSettingsKey, setSyncedProviderSettingsKey] =
    React.useState<[string, unknown] | null | undefined>(undefined);

  // Both effects below raised the spinner synchronously before starting their
  // fetch. Each guard is keyed on that effect's whole dependency set, and its
  // sentinel starts at `undefined` — a value the key itself can never take — so
  // the guard runs once on mount and then only on real changes.
  //
  // The sentinel must NOT be `null`: both keys are legitimately `null` for as
  // long as `loading` is true or no provider is selected, so a `null` sentinel
  // made `syncedKey === null` true on every render, the adjustment re-ran every
  // render, and the page died with React's "Too many re-renders" (error #301).
  const providerDefsKey: [string, unknown] | null = loading
    ? null
    : [settings.o_auth_provider, t];
  if (
    syncedProviderDefsKey === undefined ||
    syncedProviderDefsKey?.[0] !== providerDefsKey?.[0] ||
    syncedProviderDefsKey?.[1] !== providerDefsKey?.[1]
  ) {
    setSyncedProviderDefsKey(providerDefsKey);
    if (providerDefsKey !== null) {
      setProviderLoading(true);
    }
  }

  // 拉取所有 provider 及字段定义
  React.useEffect(() => {
    if (loading) return;
    fetch("/api/admin/settings/oidc")
      .then(async (res) => ({ res, data: await res.json().catch(() => null) }))
      .then(({ res, data }) => {
        if (isApiSuccess(res, data) && data.data) {
          setProviderDefs(data.data);
          const providers = Object.keys(data.data);
          setProviderList(providers);
          const initialProvider =
            settings.o_auth_provider && providers.includes(settings.o_auth_provider)
              ? settings.o_auth_provider
              : "";
          setCurrentProvider(initialProvider);
        } else {
          setProviderError(data?.message || t("settings.sso.provider_fetch_failed"));
        }
      })
      .catch(() => setProviderError(t("settings.sso.provider_fetch_failed")))
      .finally(() => setProviderLoading(false));
  }, [loading, settings.o_auth_provider, t]);

  const providerSettingsKey: [string, unknown] | null = currentProvider
    ? [currentProvider, t]
    : null;
  if (
    syncedProviderSettingsKey === undefined ||
    syncedProviderSettingsKey?.[0] !== providerSettingsKey?.[0] ||
    syncedProviderSettingsKey?.[1] !== providerSettingsKey?.[1]
  ) {
    setSyncedProviderSettingsKey(providerSettingsKey);
    if (providerSettingsKey !== null) {
      setProviderLoading(true);
    }
  }

  // 拉取当前 provider 的设置
  React.useEffect(() => {
    if (!currentProvider) return;
    fetch(`/api/admin/settings/oidc?provider=${currentProvider}`)
      .then(async (res) => ({ res, data: await res.json().catch(() => null) }))
      .then(({ res, data }) => {
        if (isApiSuccess(res, data) && data.data) {
          try {
            setProviderValues(JSON.parse((data.data as { addition?: string }).addition || "{}"));
          } catch {
            setProviderValues({});
          }
        } else {
          setProviderError(data?.message || t("settings.sso.provider_settings_fetch_failed"));
        }
      })
      .catch(() => setProviderError(t("settings.sso.provider_settings_fetch_failed")))
      .finally(() => setProviderLoading(false));
  }, [currentProvider, t]);

  // 处理保存
  const handleOidcSave = async (values: any) => {
    setProviderLoading(true);
    setProviderError("");
    const body = {
      name: currentProvider,
      addition: JSON.stringify(values),
    };
    try {
      const res = await fetch("/api/admin/settings/oidc", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      });
      const data = await res.json().catch(() => null);
      if (!isApiSuccess(res, data)) {
        setProviderError(data?.message || t("settings.sso.provider_save_failed"));
      } else {
        setProviderValues(values);
      }
    } catch {
      setProviderError(t("settings.sso.provider_save_failed"));
    }
    setProviderLoading(false);
  };

  // 渲染 provider 的输入项已抽象到 utils/renderProviders.tsx 中

  if (loading || (!providerLoading && providerList.length === 0 && !providerError)) {
    return <Loading />;
  }
  if (error) {
    return <Text color="red">{error}</Text>;
  }
  if (providerError) {
    return <Text color="red">{providerError}</Text>;
  }

  return (
    <>
      <SettingCardLabel>{t("settings.sign_on.title")}</SettingCardLabel>
      <SettingCardSwitch
        title={t("settings.sign_on.disable_password")}
        defaultChecked={settings.disable_password_login}
        onChange={async (checked) => {
          await updateSettingsWithToast({ disable_password_login: checked }, t);
        }}
        className="km-page-admin-settings-sign-on km-setting-card"
      />
      <SettingCardLabel>{t("settings.sso.title")}</SettingCardLabel>
      <SettingCardSwitch
        title={t("settings.sso.enable")}
        defaultChecked={settings.o_auth_enabled}
        description={t("settings.sso.enable_description")}
        onChange={async (checked) => {
          await updateSettingsWithToast({ o_auth_enabled: checked }, t);
        }}
        className="km-setting-card"
      />
      <SettingCardSelect
        title={String(t("settings.sso.provider"))}
        description={String(t("settings.sso.provider_description"))}
        options={providerList.map((p) => ({ value: p, label: p }))}
        value={currentProvider}
        OnSave={async (val: string) => {
          if (val === currentProvider) return;
          await updateSettingsWithToast({ o_auth_provider: val }, t);
          setCurrentProvider(val);
        }}
      />
      {providerLoading ? <Loading /> : renderProviderInputs({
        currentProvider,
        providerDefs,
        providerValues,
        translationPrefix: "settings.sso." + currentProvider,
        title: t("settings.sso.provider_fields"),
        description: t("settings.sso.provider_fields_description"),
        footer: t("settings.sso.callback_url_tips", { url: `${window.location.origin}/api/oauth_callback` }),
        setProviderValues,
        handleSave: handleOidcSave,
        t,
      })}
      <SettingCardLabel>API</SettingCardLabel>
      <APIKeysCard />
    </>
  );
}
