import { useEffect, useRef, useState, type FormEvent } from "react";
import { Button, Dialog, Flex, Text, TextField } from "@radix-ui/themes";
import { useTranslation } from "react-i18next";
import Loading from "@/components/loading";
import { answerOAuthChallenge, readOAuthChallenge, type OAuthChallenge } from "@/lib/oauthChallenge";

/** The login dialog's 2FA step for a provider sign-in, which has no password step before it. */
export default function OAuthSecondFactor() {
  const { t } = useTranslation();
  const input = useRef<HTMLInputElement>(null);
  const [challenge, setChallenge] = useState<(OAuthChallenge & { error?: string }) | null>(null);
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let left = false;
    let timer: number | undefined;
    void readOAuthChallenge().then((found) => {
      if (left) return;
      setChallenge(found);
      if (!found.pending) return;
      timer = window.setTimeout(() => setChallenge({ ...found, pending: false }), found.expires_in * 1000);
    });
    return () => {
      left = true;
      window.clearTimeout(timer);
    };
  }, []);

  if (!challenge) return <Loading />;
  const { pending, next, error } = challenge;

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (busy || !code.trim()) return;
    setBusy(true);
    const answer = await answerOAuthChallenge(code.trim());
    if (answer.signedIn) {
      // The code page must not stay in the history, and the panel starts anew with its session.
      window.location.replace(answer.next);
      return;
    }
    setBusy(false);
    // The time may have run out meanwhile, and that is final.
    setChallenge((now) => (now?.pending ? { ...now, pending: answer.pending, error: answer.message } : now));
    input.current?.focus();
    input.current?.select();
  };

  return (
    <Dialog.Root open>
      <Dialog.Content maxWidth="450px" className="km-login-dialog">
        <Dialog.Title>{t("login.title")}</Dialog.Title>
        <Dialog.Description size="2" mb="4">
          {pending ? t("account.2fa_otp_input_prompt") : error || t("server_errors.oauth_2fa_expired")}
        </Dialog.Description>
        <form className="km-login-form" onSubmit={submit}>
          <Flex direction="column" gap="3">
            {pending && (
              <>
                <label>
                  <Text as="div" size="2" mb="1" weight="bold">
                    {t("login.two_factor")}
                  </Text>
                  <TextField.Root
                    ref={input}
                    className="km-login-input"
                    name="2fa_code"
                    value={code}
                    onChange={(event) => setCode(event.target.value)}
                    autoComplete="one-time-code"
                    inputMode="numeric"
                    placeholder="000000"
                    autoFocus
                  />
                </label>
                {error && (
                  <Text as="div" size="2" color="red" className="km-login-error" role="alert">
                    {error}
                  </Text>
                )}
                <Button type="submit" disabled={busy || !code.trim()}>
                  {t(busy ? "loading" : "login.title")}
                </Button>
              </>
            )}
            <Button asChild variant={pending ? "soft" : "solid"}>
              <a href={next}>{t("login.back")}</a>
            </Button>
          </Flex>
        </form>
      </Dialog.Content>
    </Dialog.Root>
  );
}
