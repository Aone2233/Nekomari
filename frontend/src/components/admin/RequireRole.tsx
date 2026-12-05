import type { ReactNode } from "react";
import { useAccount, hasRoleAtLeast, type Role } from "@/contexts/AccountContext";

/**
 * Render children only when the signed-in account's tier is at least `minRole`.
 *
 * Why this exists as a component rather than a hook at every call site: a
 * control that a tier cannot use must not render at all. Rendering it and
 * letting the server answer `Permission denied` teaches an operator that the
 * feature is broken, and it is the same mistake the menu had before it was
 * filtered.
 *
 * The server remains the authority — `web/rpc/jsonrpc/admin.tiers.go` decides —
 * so this is only ever allowed to agree with it. A control hidden one tier too
 * high is a bug of the same size as one shown too low, which is why the tier is
 * a required argument instead of defaulting to admin.
 */
export const RequireRole = ({
  minRole,
  children,
}: {
  minRole: Role;
  children: ReactNode;
}) => {
  const { account } = useAccount();
  if (!hasRoleAtLeast(account, minRole)) return null;
  return <>{children}</>;
};

export default RequireRole;
