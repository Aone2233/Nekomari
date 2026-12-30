import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { Button, Flex, Text, TextField } from "@radix-ui/themes";
import { useTranslation } from "react-i18next";
import { useRPC2Call } from "@/contexts/RPC2Context";
import { rpcSecondFactorRefusal, type SecondFactorRefusal } from "@/lib/secondFactor";

type Answer = { token: string } | { refusal: SecondFactorRefusal } | { error: string };

async function readToken(
  call: ReturnType<typeof useRPC2Call>["call"],
  uuid: string,
  code?: string,
): Promise<Answer> {
  try {
    const { token } = await call<object, { token?: string }>("admin:getClientToken", {
      uuid,
      ...(code ? { "2fa_code": code } : {}),
    });
    // A command without its token looks right and installs an agent that cannot sign in.
    if (!token) throw new Error("The panel returned no token");
    return { token };
  } catch (error) {
    const refusal = rpcSecondFactorRefusal(error);
    if (refusal) return { refusal };
    return { error: error instanceof Error ? error.message : String(error) };
  }
}

/**
 * Reads a node's agent token once it is mounted and passes it to `children`. The server decides
 * whether that takes a one-time code, and records every read, so mount this when the token is
 * needed. Nothing else keeps the token: it is gone when the dialog around this unmounts.
 */
export function NodeToken({
  uuid,
  autoFocus,
  children,
}: {
  uuid: string;
  /** Focus the code field when it appears, for a reader who has just asked for the token. */
  autoFocus?: boolean;
  children: (token: string) => ReactNode;
}) {
  const { t } = useTranslation();
  const { call } = useRPC2Call();
  const [answer, setAnswer] = useState<Answer | null>(null);
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const id = useId();

  useEffect(() => {
    let mounted = true;
    void readToken(call, uuid).then((next) => { if (mounted) setAnswer(next); });
    return () => { mounted = false; };
  }, [call, uuid]);

  const readAgain = async () => {
    setCode(""); // good for one attempt
    setBusy(true);
    const next = await readToken(call, uuid, code.trim());
    // The form goes away with the answer; keep the keyboard here, not at the top of the dialog.
    if ("token" in next) box.current?.focus();
    setAnswer(next);
    setBusy(false);
  };

  return (
    <div ref={box} tabIndex={-1} className="flex flex-col gap-2 outline-none">
      {answer === null ? (
        <Text size="2" role="status">{t("loading")}</Text>
      ) : "token" in answer ? (
        children(answer.token)
      ) : "refusal" in answer ? (
        <form
          className="flex flex-col gap-2"
          onSubmit={(event) => {
            event.preventDefault();
            void readAgain();
          }}
        >
          <Text as="label" size="2" htmlFor={id}>{t("account.2fa_otp_input_prompt")}</Text>
          <Flex gap="2">
            <TextField.Root
              id={id}
              className="flex-1"
              value={code}
              onChange={(event) => setCode(event.target.value)}
              inputMode="numeric"
              autoComplete="one-time-code"
              maxLength={8}
              autoFocus={autoFocus}
            />
            <Button type="submit" disabled={busy || !code.trim()}>{t("common.confirm")}</Button>
          </Flex>
          {answer.refusal === "invalid" && !busy && (
            <Text size="2" color="red" role="alert">{t("plugin.replace_code_invalid")}</Text>
          )}
        </form>
      ) : (
        <Flex gap="2" align="center" justify="between">
          <Text size="2" color="red" role="alert">{answer.error}</Text>
          <Button variant="soft" disabled={busy} onClick={() => { void readAgain(); }}>{t("common.retry")}</Button>
        </Flex>
      )}
    </div>
  );
}
