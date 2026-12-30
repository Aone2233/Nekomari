import React from "react";

import { toast } from "sonner";
import { useTranslation } from "react-i18next";
import { useAccount } from "@/contexts/AccountContext";
import { AccountProvider } from "@/contexts/AccountProvider";
import {
  Badge,
  Button,
  Dialog,
  Flex,
  Skeleton,
  TextField,
} from "@radix-ui/themes";
import { Github, Globe, User } from "lucide-react";
import Loading from "@/components/loading";
import { oauth2BindUrl, oauth2UnbindUrl } from "@/lib/oauth2Binding";

const Account = () => {
  return (
    <AccountProvider>
      <InnerLayout />
    </AccountProvider>
  );
};

const InnerLayout = () => {
  const { t } = useTranslation();
  const { account, loading, error, refresh } = useAccount();
  const [usernameSaving, setUsernameSaving] = React.useState(false);
  const [passwordSaving, setPasswordSaving] = React.useState(false);
  const [passwordTwoFa, setPasswordTwoFa] = React.useState("");
  // The SSO actions are sensitive operations server-side — `/api/admin/oauth2/bind` and
  // `/unbind` both sit behind `api.RequireSensitive2FA()` — so they collect the same one-time
  // code the 2FA buttons further down this page collect, with the same field, prompt key and
  // empty-code guard. One piece of state serves both directions; only one dialog can be open.
  const [ssoCode, setSsoCode] = React.useState("");
  const [ssoBindOpen, setSsoBindOpen] = React.useState(false);
  const [ssoSaving, setSsoSaving] = React.useState(false);
  // The server lets an account without a factor through (`VerifySensitive2FACore`), so the code
  // is collected and attached only when there is one to attach. Otherwise the request stays
  // exactly the bare one it was before the gate existed.
  const ssoNeedsCode = Boolean(account?.["2fa_enabled"]);
  if (loading) {
    return <Loading />;
  }
  if (error) {
    return <div>{error.message}</div>;
  }

  function handleSubmitUsernameChange(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setUsernameSaving(true);
    fetch("/api/admin/update/user", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
      },
      body: JSON.stringify({
        uuid: account?.uuid,
        username: (event.currentTarget as HTMLFormElement).username.value,
      }),
    })
      .then((response) => {
        if (!response.ok) {
          throw new Error("Failed to update username");
        }
        return response.json();
      })
      .then(() => {
        toast.success(t("common.updated_successfully"));
      })
      .catch((error) => {
        toast.error(error.message);
      })
      .finally(() => {
        setUsernameSaving(false);
      });
  }
  function changePassword(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget as HTMLFormElement;
    const password = form.password.value;
    const password_repeat = form.password_repeat.value;
    if (!password || !password_repeat) {
      toast.error(t("account.password_empty_error"));
      return;
    }
    if (password !== password_repeat) {
      toast.error(t("account.password_mismatch_error"));
      return;
    }
    if (password.length < 8) {
      toast.error(t("account.password_too_short_error"));
      return;
    }
    if (!/(?=.*[a-z])(?=.*[A-Z])(?=.*\d)/.test(password)) {
      toast.error(t("account.password_strength_error"));
      return;
    }
    if (account?.["2fa_enabled"] && !passwordTwoFa) {
      toast.error(t("account.otp_empty_error"));
      return;
    }
    setPasswordSaving(true);
    fetch("/api/admin/update/user", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
      },
      body: JSON.stringify({
        uuid: account?.uuid,
        password: password,
        "2fa_code": passwordTwoFa,
      }),
    })
      .then(async (response) => {
        if (!response.ok) {
          const data = await response.json();
          throw new Error(data.message || "Failed to update password");
        }
        return response.json();
      })
      .then(() => {
        toast.success(t("common.updated_successfully"));
        setPasswordTwoFa("");
        setTimeout(() => {
          window.location.href = "/";
        }, 2000);
      })
      .catch((error) => {
        toast.error(error.message);
      })
      .finally(() => {
        setPasswordSaving(false);
      });
  }
  
  // SSO 辅助函数
  function getSSOInfo() {
    if (!account?.sso_id) return null;
    
    const [platform, uniqueId] = account.sso_id.split('_', 2);
    return {
      platform: platform || '',
      uniqueId: uniqueId || '',
      isBound: !!account.sso_id
    };
  }
  
  function getSSOIcon(platform: string) {
    switch (platform.toLowerCase()) {
      case 'github':
        return <Github className="size-5" />;
      case 'google':
        return <Globe className="size-5" />;
      default:
        return <User className="size-5" />;
    }
  }
  
  function getSSODisplayName(platform: string) {
    switch (platform.toLowerCase()) {
      case 'github':
        return 'GitHub';
      case 'google':
        return 'Google';
      case 'gitlab':
        return 'GitLab';
      case 'discord':
        return 'Discord';
      default:
        return platform.charAt(0).toUpperCase() + platform.slice(1);
    }
  }
  
  // The failure text this page already shows for the same class of refusal: the server's own
  // message, and never nothing. A 429 arrives here as `Too many 2FA attempts. Try again in 300
  // seconds.` from the limiter; the status is appended only when the body carries no message at
  // all, so a refusal can never look like a button that did nothing.
  const ssoErrorText = (status: number, message?: string) =>
    message || `${t("account_settings.sso_auth_failed")} (${status})`;

  // Unbind is a same-origin POST, so its refusal is shown in place — the shape
  // `TwoFactorEnabled.disable2fa` uses on this same page.
  const unbindSso = async (provider: string, code: string) => {
    setSsoSaving(true);
    try {
      const response = await fetch(oauth2UnbindUrl(ssoNeedsCode ? code : ""), {
        method: "POST",
        credentials: "same-origin",
      });
      if (!response.ok) {
        const data = await response.json().catch(() => ({}));
        throw new Error(ssoErrorText(response.status, data?.message));
      }
      toast.success(t("account_settings.unbind_sso_success", { provider }));
      setSsoCode("");
      refresh(); // 刷新用户信息
    } catch (error) {
      toast.error(t("account_settings.unbind_sso_failed", {
        provider,
        error: error instanceof Error ? error.message : t("common.unknownError"),
      }));
    } finally {
      setSsoSaving(false);
    }
  };

  // Bind has to be a top-level navigation (the endpoint answers 302 to the provider), so its code
  // can only ride the query string, and the browser — not this component — is what reports a
  // refusal. `redirect: "manual"` is how a 401/429 stays visible *here* instead of leaving the
  // operator on a bare JSON page: the probe returns the error response for a refusal and an
  // opaque redirect for an accepted code, and the navigation then does the actual binding.
  // The code is not spent by the probe (the server does not remember used codes, and only a wrong
  // one costs a try), so a valid code is still valid for the navigation that follows.
  const bindSso = async (code: string) => {
    const url = oauth2BindUrl(ssoNeedsCode ? code : "");
    if (!ssoNeedsCode) {
      // Unchanged from before the gate: no prompt, no code, no extra request.
      window.location.href = url;
      return;
    }
    setSsoSaving(true);
    try {
      const probe = await fetch(url, { redirect: "manual", credentials: "same-origin" });
      const redirecting =
        probe.type === "opaqueredirect" || (probe.status >= 300 && probe.status < 400);
      if (!probe.ok && !redirecting) {
        const data = await probe.json().catch(() => ({}));
        toast.error(ssoErrorText(probe.status, data?.message));
        return;
      }
      window.location.href = url;
    } catch (error) {
      toast.error(error instanceof Error ? error.message : t("account_settings.sso_auth_failed"));
    } finally {
      setSsoSaving(false);
    }
  };

  const confirmSSOAuth = () => {
    const ssoInfo = getSSOInfo();
    if (ssoNeedsCode && !ssoCode) {
      // Same guard, same key as the 2FA buttons: an empty code is not worth a round trip that the
      // server would only answer with 401 `2FA code is required`.
      toast.error(t("account.otp_empty_error"));
      return;
    }
    if (ssoInfo?.isBound) {
      void unbindSso(getSSODisplayName(ssoInfo.platform), ssoCode);
    } else {
      void bindSso(ssoCode);
    }
  };
  return (
    <Flex gap="4" direction="column" align="start">
      <Flex gap="4" direction="row" className="km-page-admin-account p-4" wrap="wrap">
        <Flex gap="2" direction="column" className="w-full">
          <label className="text-2xl font-bold">{t("account.title")}</label>
          <label className="text-lg">
            {t("account.greeting", { username: account?.username })}
          </label>
          <form
            className="km-account-profile-form flex gap-2 flex-col"
            onSubmit={handleSubmitUsernameChange}
          >
            <label className="font-bold" htmlFor="username">
              {t("account.change_username_title")}
            </label>

            <TextField.Root
              className="max-w-128"
              id="username"
              name="username"
              defaultValue={account?.username}
            ></TextField.Root>
            <div>
              <Button disabled={usernameSaving} type="submit">
                {t("account.change_username_button")}
              </Button>
            </div>
          </form>
          <form onSubmit={changePassword} className="km-account-password-form flex flex-col gap-2">
            <label className="font-bold" htmlFor="old_password">
              {t("account.change_password_title")}
            </label>
            <label htmlFor="password">{t("account.new_password")}</label>
            <TextField.Root
              className="max-w-128"
              id="password"
              name="password"
              type="password"
            ></TextField.Root>
            <label htmlFor="password_repeat">
              {t("account.new_password_repeat")}
            </label>
            <TextField.Root
              className="max-w-128"
              id="password_repeat"
              name="password_repeat"
              type="password"
            ></TextField.Root>
            {account?.["2fa_enabled"] ? (
              <>
                <label htmlFor="password_2fa">
                  {t("account.2fa_otp_input_prompt")}
                </label>
                <TextField.Root
                  className="max-w-128"
                  id="password_2fa"
                  name="password_2fa"
                  type="number"
                  placeholder="000000"
                  value={passwordTwoFa}
                  onChange={(e) =>
                    setPasswordTwoFa((e.target as HTMLInputElement).value)
                  }
                />
              </>
            ) : null}
            <div>
              <Button disabled={passwordSaving} type="submit">
                {t("account.change_password_button")}
              </Button>
            </div>
          </form>
        </Flex>
        <Flex direction="column" className="km-account-2fa gap-2">
          <label className="font-bold text-2xl">2FA</label>
          {account?.["2fa_enabled"] ? (
            <TwoFactorEnabled />
          ) : (
            <TwoFactorDisabled></TwoFactorDisabled>
          )}
          <label className="font-bold text-2xl mt-2">
            {t("settings.sso.title")}
          </label>

          {/* SSO账户绑定/解绑 */}
          <div className="km-account-sso mb-8 flex flex-col gap-4 ">
            {(() => {
              const ssoInfo = getSSOInfo();
              const platform = ssoInfo?.platform || '';
              const displayName = getSSODisplayName(platform);
              const icon = getSSOIcon(platform);
              
              return (
                <>
                  <label className="text-xl font-semibold flex items-center gap-2">
                    {ssoInfo?.isBound ? icon : <User className="size-5" />}
                    {ssoInfo?.isBound ? t("account_settings.sso_account_bound", { name: displayName }) : t("account_settings.sso_account")}
                  </label>
                  <div className="p-4 bg-[var(--accent-2)] rounded-lg">
                    <p>
                      {ssoInfo?.isBound ? (
                        <div className="flex items-center gap-2">
                          <Badge color="green">
                            {t("account_settings.sso_bound")}
                          </Badge>
                          {displayName} ID: {ssoInfo.uniqueId}
                        </div>
                      ) : (
                        <div className="flex items-center gap-2">
                          <Badge color="gray">
                            {t("account_settings.sso_not_bound")}
                          </Badge>
                          {t("account_settings.sso_not_bound")}
                        </div>
                      )}
                    </p>
                  </div>
                  <div>
                    {ssoInfo?.isBound ? (
                      <Dialog.Root>
                        <Dialog.Trigger>
                          <Button>{t("account_settings.unbind_sso", { provider: displayName })}</Button>
                        </Dialog.Trigger>
                        <Dialog.Content>
                          <Dialog.Title>
                            {t("account_settings.confirm_unbind")}
                          </Dialog.Title>
                          <Dialog.Description>
                            {t("account_settings.unbind_sso_warning", { provider: displayName })}
                          </Dialog.Description>
                          {ssoNeedsCode ? (
                            <Flex direction="column" gap="2" className="mt-4">
                              <label htmlFor="unbind_sso_2fa_code">
                                {t("account.2fa_otp_input_prompt")}
                              </label>
                              <TextField.Root
                                id="unbind_sso_2fa_code"
                                type="number"
                                placeholder="000000"
                                value={ssoCode}
                                onChange={(e) =>
                                  setSsoCode((e.target as HTMLInputElement).value)
                                }
                              />
                            </Flex>
                          ) : null}
                          <Flex gap="2" justify="end" className="mt-4">
                            <Dialog.Close>
                              <Button variant="soft">
                                {t("common.cancel")}
                              </Button>
                            </Dialog.Close>
                            <Button color="red" disabled={ssoSaving} onClick={confirmSSOAuth}>
                              {t("account_settings.confirm_unbind")}
                            </Button>
                          </Flex>
                        </Dialog.Content>
                      </Dialog.Root>
                    ) : ssoNeedsCode ? (
                      // Binding is a sensitive operation too, but unlike unbind it has no dialog to
                      // add the field to and it must end in a top-level navigation, so the code is
                      // collected in the same confirm dialog shape the rest of this page uses.
                      // Without a factor this branch is not taken at all: the plain button below
                      // stays a single click, with no prompt and no query parameter.
                      <Dialog.Root open={ssoBindOpen} onOpenChange={setSsoBindOpen}>
                        <Dialog.Trigger>
                          <Button>
                            <User className="size-4" />
                            {t("account_settings.bind_sso")}
                          </Button>
                        </Dialog.Trigger>
                        <Dialog.Content>
                          <Dialog.Title>
                            {t("account_settings.bind_sso")}
                          </Dialog.Title>
                          <Flex direction="column" gap="2" className="mt-4">
                            <label htmlFor="bind_sso_2fa_code">
                              {t("account.2fa_otp_input_prompt")}
                            </label>
                            <TextField.Root
                              id="bind_sso_2fa_code"
                              type="number"
                              placeholder="000000"
                              value={ssoCode}
                              onChange={(e) =>
                                setSsoCode((e.target as HTMLInputElement).value)
                              }
                            />
                          </Flex>
                          <Flex gap="2" justify="end" className="mt-4">
                            <Dialog.Close>
                              <Button variant="soft">
                                {t("common.cancel")}
                              </Button>
                            </Dialog.Close>
                            <Button disabled={ssoSaving} onClick={confirmSSOAuth}>
                              {t("common.confirm")}
                            </Button>
                          </Flex>
                        </Dialog.Content>
                      </Dialog.Root>
                    ) : (
                      <Button onClick={confirmSSOAuth}>
                        <User className="size-4" />
                        {t("account_settings.bind_sso")}
                      </Button>
                    )}
                  </div>
                </>
              );
            })()}
          </div>
          <Flex gap="4" align="center" justify="start">
            <label className="text-muted-foreground text-sm">
              {t("account_settings.looking_for_backup")}
            </label>
          </Flex>
        </Flex>
      </Flex>
    </Flex>
  );
};
const TwoFactorDisabled = () => {
  const { t, i18n } = useTranslation();
  const { refresh } = useAccount();
  const [saving, setSaving] = React.useState(false);
  const [isOpen, setIsOpen] = React.useState(false);
  const [isLoading, setIsLoading] = React.useState(true);
  const [qrcode, setQRCode] = React.useState<string | null>(null);
  const [code, setCode] = React.useState<string>("");

  // 拉取二维码：每个 setState 都在 promise 的 continuation 里，函数体内没有同步
  // setState，所以下面跟随 isOpen 的 effect 可以直接调用它。spinner 的置位改由用户
  // 打开弹窗的点击处理器负责（effect 内不允许同步 setState），置位时机不变。
  const fetchQRCode = React.useCallback(
    () =>
      fetch("/api/admin/2fa/generate")
        .then((response) => {
          if (!response.ok) {
            // 只用到一句静态文案，所以走稳定的 i18n 实例，而不是把会随语言变化的
            // `t` 加进依赖：/api/admin/2fa/generate 每次调用都会签发一个新的 TOTP
            // 密钥，切语言时重跑这个 effect 会让已经扫码的用户拿到另一个密钥。
            throw new Error(i18n.t("account.qr_fetch_error"));
          }
          return response.blob();
        })
        .then((blob) => {
          const url = URL.createObjectURL(blob);
          setQRCode(url);
        })
        .catch((err) => toast.error(err.message))
        .finally(() => setIsLoading(false)),
    [i18n],
  );

  React.useEffect(() => {
    if (isOpen) {
      fetchQRCode();
    }
    // i18n 是模块级单例（引用恒定）：请求次数仍是「每次 isOpen 变 true 一次」。
  }, [isOpen, fetchQRCode]);

  const handleEnable2fa = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!code) {
      toast.error(t("account.otp_empty_error"));
      return;
    }
    setSaving(true);
    fetch(`/api/admin/2fa/enable?code=${encodeURIComponent(code)}`, {
      method: "POST",
    })
      .then(async (res) => {
        if (!res.ok) {
          const data = await res.json();
          throw new Error(
            data.message || `Failed to enable 2FA (${res.status})`
          );
        }
        return res.json();
      })
      .then(() => {
        toast.success(t("common.updated_successfully"));
        setIsOpen(false);
        refresh();
      })
      .catch((err) => toast.error(err.message))
      .finally(() => setSaving(false));
  };

  return (
    <Flex direction="column" gap="2" className="km-account-2fa-enable">
      <label className="text-lg font-bold">{t("account.2fa_disabled")}</label>
      <Dialog.Root open={isOpen} onOpenChange={setIsOpen}>
        <Dialog.Trigger>
          <div>
            <Button
              className="w-full"
              onClick={() => {
                // 手动打开弹窗由用户操作点亮 spinner（effect 内不允许同步 setState）。
                // 与原先 effect 在 isOpen 变 true 时置位等价：该按钮是唯一入口。
                setIsLoading(true);
              }}
            >
              {t("account.enable_2fa")}
            </Button>
          </div>
        </Dialog.Trigger>
        <Dialog.Content>
          <Dialog.Title>{t("account.enable_2fa")}</Dialog.Title>
          <Flex direction="column" gap="2">
            <label>{t("account.2fa_qr_code_hint")}</label>
            <div className="flex justify-center">
              {isLoading ? (
                <Skeleton width="200px" height="200px" />
              ) : (
                <img src={qrcode!} alt="2FA QR Code" width={200} height={200} />
              )}
            </div>
            <label>{t("account.2fa_otp_input_prompt")}</label>
            <form className="km-account-2fa-form flex flex-col gap-2" onSubmit={handleEnable2fa}>
              <TextField.Root
                type="number"
                name="code"
                placeholder="000000"
                value={code}
                onChange={(e) => setCode((e.target as HTMLInputElement).value)}
              />
              <Button disabled={saving} type="submit">
                {t("account.enable_2fa")}
              </Button>
            </form>
          </Flex>
        </Dialog.Content>
      </Dialog.Root>
    </Flex>
  );
};

const TwoFactorEnabled = () => {
  const { t } = useTranslation();
  const [isOpen, setIsOpen] = React.useState(false);
  const [saving, setSaving] = React.useState(false);
  const [code, setCode] = React.useState("");
  const { refresh } = useAccount();
  // Re-enrollment is the recovery path for a lost authenticator: /disable needs a
  // code from the device that is gone, so the account password is the step-up.
  const [rebindOpen, setRebindOpen] = React.useState(false);
  const [password, setPassword] = React.useState("");
  // The OTP field is separate from the disable dialog's: sharing one state meant a
  // code typed for Disable was pre-filled into the re-enrollment field, and
  // cancelling one dialog cleared the other.
  const [rebindCode, setRebindCode] = React.useState("");
  const [qrcode, setQRCode] = React.useState<string | null>(null);
  const [isLoadingQR, setIsLoadingQR] = React.useState(false);
  // Which enrollment attempt this dialog is showing. Closing the dialog bumps it so
  // a response arriving after the user cancelled cannot reopen the QR step.
  const rebindAttempt = React.useRef(0);
  const rebindPending = React.useRef(false);
  const qrcodeRef = React.useRef<string | null>(null);

  const clearQRCode = () => {
    if (qrcodeRef.current) {
      URL.revokeObjectURL(qrcodeRef.current);
      qrcodeRef.current = null;
    }
    setQRCode(null);
  };

  React.useEffect(() => {
    return () => {
      if (qrcodeRef.current) {
        URL.revokeObjectURL(qrcodeRef.current);
      }
    };
  }, []);

  const closeRebind = () => {
    rebindAttempt.current += 1;
    setRebindOpen(false);
    setPassword("");
    setRebindCode("");
    clearQRCode();
  };

  const startRebind = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    // A second in-flight request would delete the first one's pending enrollment
    // server-side and replace the cookie, so the QR shown could not be completed.
    if (rebindPending.current) {
      return;
    }
    if (!password) {
      toast.error(t("account.password_empty_error"));
      return;
    }
    const attempt = rebindAttempt.current + 1;
    rebindAttempt.current = attempt;
    rebindPending.current = true;
    setIsLoadingQR(true);
    fetch("/api/admin/2fa/rebind", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ password }),
    })
      .then(async (response) => {
        if (!response.ok) {
          const data = await response.json().catch(() => ({}));
          throw new Error(
            data.message ||
              `Failed to start re-enrollment (${response.status})`
          );
        }
        return response.blob();
      })
      .then((blob) => {
        if (rebindAttempt.current !== attempt) {
          return;
        }
        clearQRCode();
        const url = URL.createObjectURL(blob);
        qrcodeRef.current = url;
        setQRCode(url);
      })
      .catch((error) => {
        if (rebindAttempt.current === attempt) {
          toast.error(error.message);
        }
      })
      .finally(() => {
        rebindPending.current = false;
        setIsLoadingQR(false);
      });
  };

  const finishRebind = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!rebindCode) {
      toast.error(t("account.otp_empty_error"));
      return;
    }
    setSaving(true);
    fetch(`/api/admin/2fa/enable?code=${encodeURIComponent(rebindCode)}`, {
      method: "POST",
    })
      .then(async (response) => {
        if (!response.ok) {
          const data = await response.json().catch(() => ({}));
          throw new Error(
            data.message || `Failed to replace 2FA (${response.status})`
          );
        }
        return response.json();
      })
      .then(() => {
        toast.success(t("common.updated_successfully"));
        closeRebind();
        refresh();
      })
      .catch((error) => {
        // An expired enrollment, a used-up attempt budget or a factor that changed
        // underneath all leave this enrollment dead. Go back to the password step so
        // the operator can start a fresh one instead of retrying a token that cannot
        // succeed.
        toast.error(error.message);
        clearQRCode();
        setRebindCode("");
      })
      .finally(() => setSaving(false));
  };

  const disable2fa = () => {
    if (!code) {
      toast.error(t("account.otp_empty_error"));
      return;
    }
    setSaving(true);
    fetch(`/api/admin/2fa/disable?2fa_code=${encodeURIComponent(code)}`, {
      method: "POST",
    })
      .then(async (response) => {
        if (!response.ok) {
          const data = await response.json();
          throw new Error(data.message || "Failed to disable 2FA");
        }
        return response.json();
      })
      .then(() => {
        toast.success(t("common.updated_successfully"));
        setIsOpen(false);
        setCode("");
        refresh();
      })
      .catch((error) => {
        toast.error(error.message);
      })
      .finally(() => {
        setSaving(false);
      });
  };
  return (
    <Flex direction="column" gap="2" className="km-account-2fa-disable">
      <label>{t("account.2fa_enabled")}</label>
      <div className="flex gap-2">
        <Dialog.Root open={isOpen} onOpenChange={setIsOpen}>
          <Dialog.Trigger>
            {/* Dialog.Trigger renders a <button>; wrapping the Button keeps the DOM
                from nesting one button inside another. */}
            <div>
              <Button color="red">{t("account.disable_2fa")}</Button>
            </div>
          </Dialog.Trigger>
          <Dialog.Content>
            <Dialog.Title>{t("account.disable_2fa")}</Dialog.Title>
            <Dialog.Description>
              {t("account.disable_2fa_confirmation")}
            </Dialog.Description>
            <Flex direction="column" gap="2" className="mt-4">
              <label htmlFor="disable_2fa_code">
                {t("account.2fa_otp_input_prompt")}
              </label>
              <TextField.Root
                id="disable_2fa_code"
                type="number"
                placeholder="000000"
                value={code}
                onChange={(e) => setCode((e.target as HTMLInputElement).value)}
              />
            </Flex>
            <Flex gap="2" justify="end" className="mt-4">
              <Button variant="soft" onClick={() => setIsOpen(false)}>
                {t("common.cancel")}
              </Button>
              <Button disabled={saving} color="red" onClick={disable2fa}>
                {t("common.confirm")}
              </Button>
            </Flex>
          </Dialog.Content>
        </Dialog.Root>
        <Dialog.Root
          open={rebindOpen}
          onOpenChange={(open) => (open ? setRebindOpen(true) : closeRebind())}
        >
          <Dialog.Trigger>
            <div>
              <Button variant="soft">{t("account.2fa_rebind")}</Button>
            </div>
          </Dialog.Trigger>
          <Dialog.Content>
            <Dialog.Title>{t("account.2fa_rebind")}</Dialog.Title>
            <Dialog.Description>
              {t("account.2fa_rebind_hint")}
            </Dialog.Description>
            {qrcode ? (
              <form
                className="km-account-2fa-form flex flex-col gap-2 mt-4"
                onSubmit={finishRebind}
              >
                <label>{t("account.2fa_qr_code_hint")}</label>
                <div className="flex justify-center">
                  <img src={qrcode} alt="2FA QR Code" width={200} height={200} />
                </div>
                <label htmlFor="rebind_2fa_code">
                  {t("account.2fa_otp_input_prompt")}
                </label>
                <TextField.Root
                  id="rebind_2fa_code"
                  type="number"
                  name="code"
                  placeholder="000000"
                  value={rebindCode}
                  onChange={(e) =>
                    setRebindCode((e.target as HTMLInputElement).value)
                  }
                />
                <Flex gap="2" justify="end" className="mt-4">
                  <Button variant="soft" type="button" onClick={closeRebind}>
                    {t("common.cancel")}
                  </Button>
                  <Button disabled={saving} type="submit">
                    {t("common.confirm")}
                  </Button>
                </Flex>
              </form>
            ) : (
              <form
                className="km-account-2fa-form flex flex-col gap-2 mt-4"
                onSubmit={startRebind}
              >
                <label htmlFor="rebind_2fa_password">
                  {t("account.2fa_rebind_password")}
                </label>
                <TextField.Root
                  id="rebind_2fa_password"
                  type="password"
                  name="password"
                  value={password}
                  onChange={(e) =>
                    setPassword((e.target as HTMLInputElement).value)
                  }
                />
                <Flex gap="2" justify="end" className="mt-4">
                  <Button variant="soft" type="button" onClick={closeRebind}>
                    {t("common.cancel")}
                  </Button>
                  <Button disabled={isLoadingQR} type="submit">
                    {t("account.2fa_rebind_button")}
                  </Button>
                </Flex>
              </form>
            )}
          </Dialog.Content>
        </Dialog.Root>
      </div>
    </Flex>
  );
};

export default Account;
