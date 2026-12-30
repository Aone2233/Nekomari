import React from "react";
import { toast } from "sonner";
import { useTranslation } from "react-i18next";
import {
  Badge,
  Button,
  Dialog,
  Flex,
  Select,
  Table,
  Text,
  TextField,
} from "@radix-ui/themes";
import { Plus, Trash2 } from "lucide-react";
import Loading from "@/components/loading";
import { useRPC2Call } from "@/contexts/RPC2Context";
import { useAccount, effectiveRole, type Role } from "@/contexts/AccountContext";

/**
 * Account management for the three tiers.
 *
 * The server owns the invariants this page displays rather than enforces: it
 * refuses to remove the last admin and refuses an unknown role, so the checks
 * here exist to explain a refusal before it happens, not to replace it. Every
 * write still round-trips and reports the server's answer.
 */

type UserRow = {
  uuid: string;
  username: string;
  role: Role;
  sso_type: string;
  created_at: string;
};

type RoleChange = { user: UserRow; role: Role };

const ROLE_LABEL: Record<Role, string> = {
  admin: "roles.admin",
  operator: "roles.operator",
  viewer: "roles.viewer",
};

const ROLES: Role[] = ["viewer", "operator", "admin"];

const UsersPage = () => {
  const { t } = useTranslation();
  const { call } = useRPC2Call();
  const { account } = useAccount();
  const [users, setUsers] = React.useState<UserRow[] | null>(null);
  const [error, setError] = React.useState<string | null>(null);
  const [busy, setBusy] = React.useState(false);
  const [roleChange, setRoleChange] = React.useState<RoleChange | null>(null);

  // A viewer cannot manage accounts at all; the menu entry is hidden for them,
  // but a direct URL still reaches this component.
  const canManage = effectiveRole(account) === "admin";

  // All state writes happen in the response callback, never synchronously in the
  // effect body — the same shape AccountProvider uses, and what the React
  // Compiler's `set-state-in-effect` gate requires.
  const load = React.useCallback(
    () =>
      call<Record<string, never>, { users: UserRow[] }>("admin:listUsers", {})
        .then((res) => {
          setUsers(res.users ?? []);
          setError(null);
        })
        .catch((err: Error) => {
          setError(err.message);
        }),
    [call],
  );

  React.useEffect(() => {
    if (!canManage) return;
    void load();
  }, [canManage, load]);

  if (!canManage) {
    return (
      <Text>
        {t("roles.adminOnly", "Only an admin can manage accounts.")}
      </Text>
    );
  }
  if (error) {
    return <Text color="red">{error}</Text>;
  }
  if (users === null) {
    return <Loading />;
  }

  const adminCount = users.filter((u) => u.role === "admin").length;
  const isLastAdmin = (u: UserRow) => u.role === "admin" && adminCount <= 1;

  function chooseRole(user: UserRow, role: Role) {
    if (role === user.role) return;
    // The server asks accounts with 2FA for a code before it changes a role.
    if (account?.["2fa_enabled"]) setRoleChange({ user, role });
    else void changeRole({ user, role });
  }

  async function changeRole({ user, role }: RoleChange, code?: string) {
    setBusy(true);
    try {
      const res = await call<Record<string, string>, { previous: string }>("admin:setUserRole", {
        uuid: user.uuid,
        role,
        ...(code ? { "2fa_code": code } : {}),
      });
      setRoleChange(null);
      // A demotion ends the account's sessions server-side, so this is worth
      // saying rather than letting the operator discover it at the next request.
      if (res.previous === "admin" && role !== "admin") {
        toast.success(
          t("roles.demoted", "Role changed; that account has been signed out."),
        );
      } else {
        toast.success(t("roles.changed", "Role changed."));
      }
      await load();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function remove(user: UserRow) {
    if (isLastAdmin(user)) {
      toast.error(
        t("roles.lastAdmin", "Refusing to remove the last admin; promote another account first."),
      );
      return;
    }
    setBusy(true);
    try {
      await call("admin:deleteUser", { uuid: user.uuid });
      toast.success(t("roles.deleted", "Account deleted."));
      await load();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <Flex direction="column" gap="3">
      <Flex justify="between" align="center">
        <Text size="4" weight="bold">
          {t("roles.title", "Accounts")}
        </Text>
        <CreateUserDialog
          onCreated={load}
          busy={busy}
          setBusy={setBusy}
        />
      </Flex>

      <Table.Root>
        <Table.Header>
          <Table.Row>
            <Table.ColumnHeaderCell>
              {t("roles.username", "Username")}
            </Table.ColumnHeaderCell>
            <Table.ColumnHeaderCell>{t("roles.role", "Role")}</Table.ColumnHeaderCell>
            <Table.ColumnHeaderCell>SSO</Table.ColumnHeaderCell>
            <Table.ColumnHeaderCell />
          </Table.Row>
        </Table.Header>
        <Table.Body>
          {users.map((user) => (
            <Table.Row key={user.uuid}>
              <Table.RowHeaderCell>
                {user.username}
                {user.uuid === account?.uuid ? (
                  <Badge ml="2" color="gray">
                    {t("roles.you", "you")}
                  </Badge>
                ) : null}
              </Table.RowHeaderCell>
              <Table.Cell>
                <Select.Root
                  value={user.role}
                  onValueChange={(value) => chooseRole(user, value as Role)}
                  disabled={busy || isLastAdmin(user)}
                >
                  <Select.Trigger />
                  <Select.Content>
                    {ROLES.map((role) => (
                      <Select.Item key={role} value={role}>
                        {t(ROLE_LABEL[role], role)}
                      </Select.Item>
                    ))}
                  </Select.Content>
                </Select.Root>
              </Table.Cell>
              <Table.Cell>{user.sso_type || "—"}</Table.Cell>
              <Table.Cell>
                <Button
                  variant="ghost"
                  color="red"
                  disabled={busy || isLastAdmin(user)}
                  onClick={() => void remove(user)}
                >
                  <Trash2 size={16} />
                </Button>
              </Table.Cell>
            </Table.Row>
          ))}
        </Table.Body>
      </Table.Root>

      {roleChange ? (
        <RoleCodeDialog
          change={roleChange}
          busy={busy}
          onCode={(code) => void changeRole(roleChange, code)}
          onClose={() => setRoleChange(null)}
        />
      ) : null}

      {adminCount <= 1 ? (
        <Text size="1" color="gray">
          {t(
            "roles.lastAdminHint",
            "The last admin cannot be removed or demoted. Create another admin first.",
          )}
        </Text>
      ) : null}
    </Flex>
  );
};

/** The one-time code that the server asks accounts with 2FA for. */
const CodeField = ({
  id,
  code,
  setCode,
  autoFocus,
}: {
  id: string;
  code: string;
  setCode: (value: string) => void;
  autoFocus?: boolean;
}) => {
  const { t } = useTranslation();
  return (
    <label htmlFor={id} className="flex flex-col gap-2">
      <Text size="2">{t("account.2fa_otp_input_prompt")}</Text>
      <TextField.Root
        id={id}
        value={code}
        onChange={(e) => setCode(e.target.value)}
        inputMode="numeric"
        autoComplete="one-time-code"
        maxLength={8}
        autoFocus={autoFocus}
      />
    </label>
  );
};

/** Holds a chosen role back until there is a code to send with it. */
const RoleCodeDialog = ({
  change: { user, role },
  busy,
  onCode,
  onClose,
}: {
  change: RoleChange;
  busy: boolean;
  onCode: (code: string) => void;
  onClose: () => void;
}) => {
  const { t } = useTranslation();
  const [code, setCode] = React.useState("");

  return (
    <Dialog.Root
      open
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <Dialog.Content maxWidth="420px">
        <Dialog.Title>{t("roles.changeTitle", "Change role")}</Dialog.Title>
        <Dialog.Description size="2" mb="3">
          {user.username}: {t(ROLE_LABEL[user.role], user.role)} → {t(ROLE_LABEL[role], role)}
        </Dialog.Description>
        <form
          onSubmit={(event) => {
            event.preventDefault();
            onCode(code.trim());
            setCode(""); // good for one attempt
          }}
        >
          <CodeField id="role-change-otp" code={code} setCode={setCode} autoFocus />
          <Flex gap="2" mt="3" justify="end">
            <Button type="button" variant="soft" onClick={onClose}>
              {t("common.cancel", "Cancel")}
            </Button>
            <Button type="submit" disabled={busy || !code.trim()}>
              {t("common.save", "Save")}
            </Button>
          </Flex>
        </form>
      </Dialog.Content>
    </Dialog.Root>
  );
};

const CreateUserDialog = ({
  onCreated,
  busy,
  setBusy,
}: {
  onCreated: () => Promise<void>;
  busy: boolean;
  setBusy: (value: boolean) => void;
}) => {
  const { t } = useTranslation();
  const { call } = useRPC2Call();
  const { account } = useAccount();
  const [open, setOpen] = React.useState(false);
  const [username, setUsername] = React.useState("");
  const [password, setPassword] = React.useState("");
  const [role, setRole] = React.useState<Role>("viewer");
  const [code, setCode] = React.useState("");

  // The server asks accounts with 2FA for a code before it creates another one.
  const needsCode = Boolean(account?.["2fa_enabled"]);
  const incomplete = !username || !password || (needsCode && !code.trim());

  async function submit() {
    if (incomplete) return;
    setBusy(true);
    try {
      await call("admin:createUser", {
        username,
        password,
        role,
        ...(needsCode ? { "2fa_code": code.trim() } : {}),
      });
      toast.success(t("roles.created", "Account created."));
      setOpen(false);
      setUsername("");
      setPassword("");
      setRole("viewer");
      await onCreated();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setCode(""); // good for one attempt
      setBusy(false);
    }
  }

  return (
    <Dialog.Root
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        setCode("");
      }}
    >
      <Dialog.Trigger>
        <Button disabled={busy}>
          <Plus size={16} />
          {t("roles.create", "New account")}
        </Button>
      </Dialog.Trigger>
      <Dialog.Content maxWidth="420px">
        <Dialog.Title>{t("roles.create", "New account")}</Dialog.Title>
        <Flex direction="column" gap="2" mt="2">
          <Text size="2">{t("roles.username", "Username")}</Text>
          <TextField.Root
            value={username}
            onChange={(e) => setUsername(e.target.value)}
          />
          <Text size="2">{t("roles.password", "Password")}</Text>
          <TextField.Root
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
          <Text size="2">{t("roles.role", "Role")}</Text>
          <Select.Root value={role} onValueChange={(v) => setRole(v as Role)}>
            <Select.Trigger />
            <Select.Content>
              {ROLES.map((r) => (
                <Select.Item key={r} value={r}>
                  {t(ROLE_LABEL[r], r)}
                </Select.Item>
              ))}
            </Select.Content>
          </Select.Root>
          {needsCode ? (
            <CodeField id="new-account-otp" code={code} setCode={setCode} />
          ) : null}
        </Flex>
        <Flex gap="2" mt="3" justify="end">
          <Dialog.Close>
            <Button variant="soft">{t("common.cancel", "Cancel")}</Button>
          </Dialog.Close>
          <Button onClick={() => void submit()} disabled={busy || incomplete}>
            {t("common.save", "Save")}
          </Button>
        </Flex>
      </Dialog.Content>
    </Dialog.Root>
  );
};

export default UsersPage;
