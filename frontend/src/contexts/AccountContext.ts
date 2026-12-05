import React from "react";
export type Role = "admin" | "operator" | "viewer";
export type Account = {
  logged_in: boolean;
  sso_id: string;
  sso_type: string;
  username: string;
  uuid: string;
  "2fa_enabled": boolean;
  /**
   * Present since the roles slice. The server reads a legacy empty value as
   * `admin`, so an older panel that omits the field must be treated the same
   * way rather than hiding every control from a working admin.
   */
  role?: Role;
};
export interface AccountContextType{
    account: Account | null;
    loading: boolean;
    error: Error | null;
    refresh: () => void;
}
export const AccountContext = React.createContext<AccountContextType | undefined>(undefined);

/** Role tiers as the server ranks them; higher can do what lower can. */
export const ROLE_RANK: Record<Role, number> = { viewer: 1, operator: 2, admin: 3 };

/**
 * The effective role of an account. An absent role is `admin` because that is
 * what the permission layer decides for the same account, and a panel that
 * hides a control the server would allow is its own kind of bug.
 */
export const effectiveRole = (account: Account | null | undefined): Role => {
  const role = account?.role;
  if (role === "admin" || role === "operator" || role === "viewer") return role;
  return "admin";
};

/** True when the account's tier is at least `required`. */
export const hasRoleAtLeast = (
  account: Account | null | undefined,
  required: Role,
): boolean => ROLE_RANK[effectiveRole(account)] >= ROLE_RANK[required];

// 自定义Hook
export const useAccount = () => {
    const context = React.useContext(AccountContext);
    if (!context) {
        throw new Error("useAccount must be used within an AccountProvider");
    }
    return context;
}
