/**
 * Why the server refused a sensitive operation, and so whether to ask again. It also refuses
 * with "throttled", when the account has no tries left. Another code does not help then, so for
 * a page that is an error like any other, and its message says how long to wait.
 */
export type SecondFactorRefusal = "required" | "invalid";

/** Asks the operator for a one-time code; null means they declined. */
export type SecondFactorPrompt = (
  refusal: SecondFactorRefusal,
) => Promise<string | null>;

function refusalIn(data: unknown): SecondFactorRefusal | null {
  if (data === null || typeof data !== "object") return null;
  const reason = (data as { second_factor?: unknown }).second_factor;
  return reason === "required" || reason === "invalid" ? reason : null;
}

/**
 * Reads the marker `api.RespondSensitive2FARefusal` puts on a 403. Such a refusal
 * happens before anything changed, so the same request can be repeated with a code.
 */
export function secondFactorRefusal(
  status: number,
  payload: unknown,
): SecondFactorRefusal | null {
  if (status !== 403 || payload === null || typeof payload !== "object") return null;
  return refusalIn((payload as { data?: unknown }).data);
}

/** The same marker on an error the RPC client threw (`sensitive2FAErrorResponse` in transport.go). */
export function rpcSecondFactorRefusal(error: unknown): SecondFactorRefusal | null {
  if (error === null || typeof error !== "object") return null;
  return refusalIn((error as { data?: unknown }).data);
}
