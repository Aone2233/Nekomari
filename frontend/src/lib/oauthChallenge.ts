import i18n from "i18next";
import { isApiSuccess } from "./apiResponse";
import { localizeServerError } from "./serverError";

const PATH = "/api/oauth/2fa";

/**
 * A provider sign-in that still needs its 2FA code. Its token is in an HttpOnly cookie,
 * so the page only learns whether there is one, for how many seconds, and where to go.
 */
export type OAuthChallenge = { pending: boolean; expires_in: number; next: string };

export type OAuthAnswer =
  | { signedIn: true; next: string }
  | { signedIn: false; pending: boolean; message: string };

/**
 * Without a usable answer the sign-in counts as pending: the browser has just come from
 * the provider, and posting the code tells for certain.
 */
export async function readOAuthChallenge(): Promise<OAuthChallenge> {
  try {
    const response = await fetch(PATH);
    const payload: unknown = await response.json();
    if (isApiSuccess<OAuthChallenge>(response, payload) && payload.data) return payload.data;
  } catch {
    // Offline, or an answer that is not the panel's.
  }
  return { pending: true, expires_in: 300, next: "/admin/dashboard" };
}

/** Only the panel's own word ends a sign-in; after any other failure the code can be sent again. */
export async function answerOAuthChallenge(code: string): Promise<OAuthAnswer> {
  try {
    const response = await fetch(PATH, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ "2fa_code": code }),
    });
    const payload: unknown = await response.json().catch(() => null);
    if (isApiSuccess<{ next: string }>(response, payload) && payload.data?.next) {
      return { signedIn: true, next: payload.data.next };
    }
    const refusal = payload as { message?: string; data?: { pending?: boolean } } | null;
    return {
      signedIn: false,
      pending: refusal?.data?.pending !== false,
      message: localizeServerError(payload, refusal?.message || `HTTP ${response.status}`, i18n),
    };
  } catch (error) {
    return { signedIn: false, pending: true, message: error instanceof Error ? error.message : String(error) };
  }
}
