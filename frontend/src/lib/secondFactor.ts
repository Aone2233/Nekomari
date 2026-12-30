/** Why the server refused a sensitive operation, and so whether to ask again. */
export type SecondFactorRefusal = "required" | "invalid";

/** Asks the operator for a one-time code; null means they declined. */
export type SecondFactorPrompt = (
  refusal: SecondFactorRefusal,
) => Promise<string | null>;

/**
 * Reads the marker `api.RespondSensitive2FARefusal` puts on a 403. Such a refusal
 * happens before anything changed, so the same request can be repeated with a code.
 */
export function secondFactorRefusal(
  status: number,
  payload: unknown,
): SecondFactorRefusal | null {
  if (status !== 403 || payload === null || typeof payload !== "object") return null;
  const data = (payload as { data?: unknown }).data;
  if (data === null || typeof data !== "object") return null;
  const reason = (data as { second_factor?: unknown }).second_factor;
  return reason === "required" || reason === "invalid" ? reason : null;
}
