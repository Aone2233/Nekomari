import { localizeServerError } from "./serverError";
import i18n from "i18next";

export type ApiSuccess<T = unknown> = {
  status: "success";
  message?: string;
  data?: T;
  [key: string]: unknown;
};

export class ApiResponseError extends Error {
  readonly committed: boolean;
  readonly taskId?: number;

  constructor(message: string, committed: boolean, taskId?: number) {
    super(message);
    this.name = "ApiResponseError";
    this.committed = committed;
    this.taskId = taskId;
  }
}

/** REST envelopes only: HTTP success cannot turn a business refusal into a save. */
export async function requireApiSuccess<T = unknown>(
  response: Response,
  invalidMessage = "Invalid API response",
): Promise<ApiSuccess<T>> {
  const payload: unknown = await response.json().catch(() => null);
  return assertApiSuccess<T>(response, payload, invalidMessage);
}

/** One definition of the success envelope: object, status "success", message textual. */
function isSuccessEnvelope(payload: unknown): payload is ApiSuccess {
  return payload !== null && typeof payload === "object" && !Array.isArray(payload) &&
    "status" in payload && payload.status === "success" &&
    (!("message" in payload) || typeof payload.message === "string");
}

/**
 * Polling probes (waiting for a server state, not saving) need the same envelope
 * definition without the throw: "not ready yet" is a retry, not an error.
 */
export function isApiSuccess<T = unknown>(
  response: Pick<Response, "ok" | "status">,
  payload: unknown,
): payload is ApiSuccess<T> {
  return response.ok && isSuccessEnvelope(payload);
}

/** Also supports XHR and callers that preserve a domain-specific error type. */
export function assertApiSuccess<T = unknown>(
  response: Pick<Response, "ok" | "status">,
  payload: unknown,
  invalidMessage = "Invalid API response",
): ApiSuccess<T> {
  if (response.ok && isSuccessEnvelope(payload)) {
    return payload as ApiSuccess<T>;
  }
  const message = payload !== null && typeof payload === "object" &&
    !Array.isArray(payload) && "message" in payload &&
    typeof payload.message === "string" && payload.message.trim()
      ? payload.message : response.ok ? invalidMessage : `HTTP ${response.status}`;
  const record = payload !== null && typeof payload === "object" && !Array.isArray(payload)
    ? payload as Record<string, unknown> : null;
  const committed = record?.committed === true;
  const id = record?.task_id;
  const taskId = committed && typeof id === "number" && Number.isSafeInteger(id) && id > 0 ? id : undefined;
  throw new ApiResponseError(localizeServerError(payload, message, i18n), committed, taskId);
}
