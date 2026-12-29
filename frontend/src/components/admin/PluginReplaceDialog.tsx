import { useState } from "react";
import { Button, Dialog, Flex, Text, TextField } from "@radix-ui/themes";
import { useTranslation } from "react-i18next";
import type { SecondFactorRefusal } from "@/lib/secondFactor";

type Props = {
  refusal: SecondFactorRefusal | null;
  onAnswer: (code: string | null) => void;
};

function CodeForm({ refusal, onAnswer }: Props) {
  const { t } = useTranslation();
  const [code, setCode] = useState("");
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        if (code.trim()) onAnswer(code.trim());
      }}
    >
      <Flex direction="column" gap="2">
        <Text as="label" size="2" htmlFor="plugin-replace-otp">
          {t("account.2fa_otp_input_prompt", "One-time password")}
        </Text>
        <TextField.Root
          id="plugin-replace-otp"
          autoFocus
          value={code}
          onChange={(event) => setCode(event.target.value)}
          inputMode="numeric"
          autoComplete="one-time-code"
          maxLength={8}
        />
        {refusal === "invalid" && (
          <Text size="2" color="red" role="alert">
            {t(
              "plugin.replace_code_invalid",
              "The one-time password is wrong or has expired. Enter a new one.",
            )}
          </Text>
        )}
      </Flex>
      <Flex gap="2" justify="end" mt="4">
        <Button type="button" variant="soft" onClick={() => onAnswer(null)}>
          {t("common.cancel", "Cancel")}
        </Button>
        <Button type="submit" disabled={!code.trim()}>
          {t("common.confirm", "Confirm")}
        </Button>
      </Flex>
    </form>
  );
}

/** Shown only when the server says the package would replace an enabled plugin. */
export default function PluginReplaceDialog({ refusal, onAnswer }: Props) {
  const { t } = useTranslation();
  return (
    <Dialog.Root
      open={refusal !== null}
      onOpenChange={(open) => {
        if (!open) onAnswer(null);
      }}
    >
      <Dialog.Content maxWidth="420px">
        <Dialog.Title>
          {t("plugin.replace_confirm_title", "Replace enabled plugin")}
        </Dialog.Title>
        <Dialog.Description size="2" color="gray" mb="3">
          {t(
            "plugin.replace_confirm_desc",
            "This plugin is enabled, so the new code runs immediately with the permissions already approved. Enter the one-time password from your authenticator app to continue.",
          )}
        </Dialog.Description>
        <CodeForm refusal={refusal} onAnswer={onAnswer} />
      </Dialog.Content>
    </Dialog.Root>
  );
}
