import { createRoot } from "react-dom/client";
import { I18nextProvider } from "react-i18next";
import { Theme } from "@radix-ui/themes";
import { MemoryRouter } from "react-router-dom";
import UsersPage from "../src/pages/admin/users";
import { Toaster } from "../src/components/ui/sonner";
import { AccountContext, type Role } from "../src/contexts/AccountContext";
import { RPC2Context, type RPC2ContextType } from "../src/contexts/RPC2Context";
import { RPC2Client } from "../src/lib/rpc2";
import { RPC2ConnectionState } from "../src/types/rpc2";
import i18n, { initI18n, ensureLanguage } from "../src/i18n/config";
import "@radix-ui/themes/styles.css";
import "../src/global.css";

/**
 * Mounted fixture for `/admin/users`.
 *
 * The page is the only place a tier can be changed, and the rules that matter are
 * the refusals: the last admin cannot be demoted or deleted, and the account you
 * are signed in as cannot be deleted. Both are enforced server-side, so this
 * fixture stubs the RPC layer and checks what the *page* does with an answer —
 * that a refusal is shown, and that the controls a tier cannot use are disabled
 * before the click rather than after it.
 */

const params = new URLSearchParams(location.search);
await initI18n();
await ensureLanguage(params.get("language") ?? "en");
await i18n.changeLanguage(params.get("language") ?? "en");

type Call = { method: string; params: Record<string, unknown> };
const calls: Call[] = [];
Object.assign(window, { __usersCalls: calls });

type Row = { uuid: string; username: string; role: Role; sso_type: string; created_at: string };

const signedInUuid = "00000000-0000-4000-9000-00000000000a";
const meRole = (params.get("role") ?? "admin") as Role;
const twoFactor = params.get("twoFactor") === "1";

// Two admins by default, so a demotion is permitted and the last-admin rule only
// applies when a test asks for it with `?admins=1`.
const users: Row[] = [
  { uuid: signedInUuid, username: "signed-in", role: "admin", sso_type: "", created_at: "2026-01-01T00:00:00Z" },
  { uuid: "00000000-0000-4000-9000-00000000000b", username: "other-admin", role: "admin", sso_type: "", created_at: "2026-01-02T00:00:00Z" },
  { uuid: "00000000-0000-4000-9000-00000000000c", username: "a-viewer", role: "viewer", sso_type: "github", created_at: "2026-01-03T00:00:00Z" },
];
if (params.get("admins") === "1") {
  users.splice(1, 1);
}

const refusals: Record<string, string> = {};
if (params.get("selfDelete") === "1") {
  refusals["deleteUser:" + signedInUuid] =
    "You cannot delete the account you are signed in as; sign in as another admin first";
}

const rpc = {
  // `useRPC2Call` delegates to `client.call`, so the stub client is where the
  // answers come from. `client` is assigned after `call` is defined below.
  client: {} as RPC2Client,
  connectionState: RPC2ConnectionState.Connected,
  isConnected: true,
  error: null,
  connect: async () => {},
  disconnect: () => {},
} as unknown as RPC2ContextType;

const call = async <TParams, TResult>(method: string, callParams?: TParams): Promise<TResult> => {
  const body = (callParams ?? {}) as Record<string, unknown>;
  calls.push({ method, params: body });
  if (method === "admin:listUsers") {
    return { users } as unknown as TResult;
  }
  if (method === "admin:setUserRole") {
    if (twoFactor && body["2fa_code"] !== "123456") throw new Error("Invalid 2FA code");
    const uuid = String(body.uuid);
    const role = body.role as Role;
    const target = users.find((entry) => entry.uuid === uuid);
    const admins = users.filter((entry) => entry.role === "admin").length;
    if (target && target.role === "admin" && role !== "admin" && admins <= 1) {
      throw new Error("refusing to remove the last admin; promote another account first");
    }
    const previous = target?.role;
    if (target) target.role = role;
    return { previous, role } as unknown as TResult;
  }
  if (method === "admin:createUser") {
    if (twoFactor && body["2fa_code"] !== "123456") throw new Error("Invalid 2FA code");
    users.push({
      uuid: "00000000-0000-4000-9000-" + String(users.length).padStart(12, "0"),
      username: String(body.username), role: body.role as Role, sso_type: "", created_at: "2026-01-04T00:00:00Z",
    });
    return { uuid: "created", username: body.username, role: body.role } as unknown as TResult;
  }
  if (method === "admin:deleteUser") {
    const uuid = String(body.uuid);
    const refusal = refusals["deleteUser:" + uuid];
    if (refusal) throw new Error(refusal);
    const index = users.findIndex((entry) => entry.uuid === uuid);
    if (index >= 0) users.splice(index, 1);
    return { deleted: uuid } as unknown as TResult;
  }
  return {} as TResult;
};

const account = {
  logged_in: true, username: "signed-in", uuid: signedInUuid,
  sso_id: "", sso_type: "", "2fa_enabled": twoFactor, role: meRole,
};

(rpc.client as unknown as { call: typeof call }).call = call;

createRoot(document.getElementById("root")!).render(
  <I18nextProvider i18n={i18n}>
    <Theme>
      <MemoryRouter initialEntries={["/admin/users"]}>
        <AccountContext.Provider value={{ account, loading: false, error: null, refresh: () => {} }}>
          <RPC2Context.Provider value={rpc}>
            <div style={{ padding: 24, maxWidth: 900 }}>
              <UsersPage />
            </div>
            {/* The page reports every refusal and success through a toast, so the
                fixture needs somewhere for it to land — `App.tsx` mounts this for
                the same reason. */}
            <Toaster />
          </RPC2Context.Provider>
        </AccountContext.Provider>
      </MemoryRouter>
    </Theme>
  </I18nextProvider>,
);

Object.assign(window, { __usersRpcCall: call });
