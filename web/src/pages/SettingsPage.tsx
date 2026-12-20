import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, KeyRound, Loader2, Monitor, Moon, MoreHorizontal, Plus, SlidersHorizontal, Sun, TriangleAlert, UserRound, UsersRound } from "lucide-react";
import { useState, type FormEvent, type ReactNode } from "react";
import { Navigate, NavLink, Outlet } from "react-router";
import { CopyButton } from "@/components/bits";
import { DocsLink } from "@/components/EmptyState";
import { TopBar } from "@/components/Layout";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Field, Input } from "@/components/ui/input";
import { Menu } from "@/components/ui/menu";
import { Select } from "@/components/ui/select";
import { Tooltip } from "@/components/ui/tooltip";
import {
  changePassword,
  createApiKey,
  createUser,
  deleteApiKey,
  deleteUser,
  listApiKeys,
  listUsers,
  resetUserPassword,
  revokeApiKey,
  updateMe,
  updateUser,
  type ApiKey,
  type Role,
  type User,
} from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { usePrefs, type Theme } from "@/lib/prefs";
import { SDK_INSTALL } from "@/lib/sdk";
import { cn, formatAbsolute, formatRelative } from "@/lib/utils";
import { FormError } from "./AuthPages";

/**
 * Settings: a side menu and the selected section. Profile, API keys (members
 * and admins) and Users (admins) exist only with auth on; Preferences always.
 */
export function SettingsLayout() {
  const auth = useAuth().data;
  const user = auth?.enabled ? auth.user : null;
  const authOn = !!user;
  const tabs = [
    ...(user ? [{ to: "/settings/profile", label: "Profile", icon: <UserRound /> }] : []),
    ...(user && user.role !== "viewer" ? [{ to: "/settings/api-keys", label: "API keys", icon: <KeyRound /> }] : []),
    ...(user?.role === "admin" ? [{ to: "/settings/users", label: "Users", icon: <UsersRound /> }] : []),
    { to: "/settings/preferences", label: "Preferences", icon: <SlidersHorizontal /> },
  ];
  return (
    <>
      <TopBar plain>
        <h1 className="font-semibold">Settings</h1>
      </TopBar>
      <div className="flex-1 overflow-auto">
        <div className="mx-auto flex max-w-5xl flex-col gap-6 px-6 py-8 md:flex-row md:gap-10">
          <div className="shrink-0 md:w-44">
            <nav className="flex gap-0.5 md:flex-col" aria-label="Settings">
              {tabs.map((t) => (
                <NavLink
                  key={t.to}
                  to={t.to}
                  className={({ isActive }) =>
                    cn(
                      "flex h-8 items-center gap-2.5 rounded-md px-2 text-[13px] [&_svg]:size-4",
                      isActive ? "bg-surface-2 font-medium text-foreground [&_svg]:text-accent" : "text-muted hover:bg-surface-2/60 hover:text-foreground",
                    )
                  }
                >
                  {t.icon}
                  {t.label}
                </NavLink>
              ))}
            </nav>
            {!authOn && (
              <p className="mt-4 hidden text-[12px] text-muted md:block">
                Authentication is off. Set <code className="font-mono text-foreground">SYMOD_ENABLE_AUTH=true</code> for an account and API keys.
              </p>
            )}
          </div>
          <div className="min-w-0 flex-1">
            <Outlet />
          </div>
        </div>
      </div>
    </>
  );
}

/** /settings opens the first section. */
export function SettingsIndex() {
  const auth = useAuth().data;
  return <Navigate to={auth?.enabled && auth.user ? "profile" : "preferences"} replace />;
}

export function PreferencesSettings() {
  const { theme, setTheme } = usePrefs();
  const options: { value: Theme; label: string; hint: string; icon: ReactNode }[] = [
    { value: "system", label: "System", hint: "Follow your computer", icon: <Monitor /> },
    { value: "light", label: "Light", hint: "Always light", icon: <Sun /> },
    { value: "dark", label: "Dark", hint: "Always dark", icon: <Moon /> },
  ];
  return (
    <div className="max-w-xl">
      <SectionHeader title="Preferences" description="Saved in this browser." />
      <h3 className="mb-2 text-[13px] font-medium">Theme</h3>
      <div className="grid grid-cols-3 gap-3" role="radiogroup" aria-label="Theme">
        {options.map((o) => (
          <button
            key={o.value}
            role="radio"
            aria-checked={theme === o.value}
            onClick={() => setTheme(o.value)}
            className={cn(
              "flex cursor-pointer flex-col items-start gap-2 rounded-lg border p-3 text-left transition-colors [&_svg]:size-4",
              theme === o.value ? "border-accent bg-accent-soft ring-1 ring-accent" : "hover:bg-surface-2",
            )}
          >
            <span className={theme === o.value ? "text-accent" : "text-muted"}>{o.icon}</span>
            <span>
              <span className="block text-[13px] font-medium">{o.label}</span>
              <span className="block text-[12px] text-muted">{o.hint}</span>
            </span>
          </button>
        ))}
      </div>
    </div>
  );
}

function SectionHeader({ title, description, action }: { title: string; description?: ReactNode; action?: ReactNode }) {
  return (
    <div className="mb-6 flex items-start gap-4 border-b pb-4">
      <div className="flex-1">
        <h2 className="text-[16px] font-semibold">{title}</h2>
        {description && <p className="mt-1 text-[13px] text-muted">{description}</p>}
      </div>
      {action}
    </div>
  );
}

export function ProfileSettings() {
  const auth = useAuth().data;
  const user = auth?.enabled ? auth.user : null;
  if (!user) return <Navigate to="/settings/preferences" replace />;
  return <Profile user={user} />;
}

function Profile({ user }: { user: User }) {
  const qc = useQueryClient();
  const [name, setName] = useState(user.name);
  const saveName = useMutation({
    mutationFn: () => updateMe(name),
    onSuccess: (u) => qc.setQueryData(["auth"], { enabled: true, setup_required: false, user: u }),
  });
  const unchanged = name.trim() === user.name;

  return (
    <div className="max-w-md">
      <SectionHeader title="Profile" description="How you appear in Symod, and your password." />
      <dl className="mb-6 divide-y rounded-lg border text-[13px]">
        <div className="flex items-baseline gap-4 px-4 py-3">
          <dt className="w-20 shrink-0 text-muted">Username</dt>
          <dd className="min-w-0 truncate font-medium">{user.username}</dd>
        </div>
        <div className="flex items-baseline gap-4 px-4 py-3">
          <dt className="w-20 shrink-0 text-muted">Role</dt>
          <dd className="min-w-0">
            <span className="rounded bg-surface-2 px-1.5 py-0.5 text-[12px] font-medium">{ROLES.find((r) => r.value === user.role)?.label ?? user.role}</span>
            <p className="mt-1.5 text-[12px] text-muted">{ROLE_HINTS[user.role]} An admin can change it.</p>
          </dd>
        </div>
      </dl>
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          saveName.mutate();
        }}
      >
        <Field label="Display name" hint="Shown in the app instead of the username.">
          <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={100} placeholder={user.username} />
        </Field>
        {saveName.isError && <FormError message={saveName.error.message} />}
        <div className="flex items-center gap-3">
          <Button type="submit" size="md" variant="primary" disabled={saveName.isPending || unchanged}>
            Save
          </Button>
          {saveName.isSuccess && unchanged && <Saved>Saved</Saved>}
        </div>
      </form>
      <PasswordForm />
    </div>
  );
}

function Saved({ children }: { children: ReactNode }) {
  return (
    <span className="inline-flex items-center gap-1 text-[13px] text-accent">
      <Check className="size-3.5" />
      {children}
    </span>
  );
}

function PasswordForm() {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [confirm, setConfirm] = useState("");
  const [mismatch, setMismatch] = useState(false);
  const m = useMutation({
    mutationFn: () => changePassword(current, next),
    onSuccess: () => {
      setCurrent("");
      setNext("");
      setConfirm("");
    },
  });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    setMismatch(next !== confirm);
    if (next === confirm) m.mutate();
  };
  return (
    <form onSubmit={submit} className="mt-10 flex flex-col gap-4 border-t pt-6">
      <div>
        <h3 className="text-[14px] font-semibold">Change password</h3>
        <p className="mt-0.5 text-[13px] text-muted">Other browsers where you are logged in will be logged out.</p>
      </div>
      <Field label="Current password">
        <Input type="password" autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} required />
      </Field>
      <Field label="New password" hint="At least 10 characters.">
        <Input type="password" autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} required minLength={10} />
      </Field>
      <Field label="Confirm new password">
        <Input type="password" autoComplete="new-password" value={confirm} onChange={(e) => setConfirm(e.target.value)} required />
      </Field>
      {mismatch && <FormError message="The new passwords do not match." />}
      {m.isError && <FormError message={m.error.message} />}
      <div className="flex items-center gap-3">
        <Button type="submit" size="md" disabled={m.isPending}>
          {m.isPending && <Loader2 className="animate-spin" />}
          Change password
        </Button>
        {m.isSuccess && <Saved>Password changed</Saved>}
      </div>
    </form>
  );
}

export function ApiKeySettings() {
  const auth = useAuth().data;
  if (!auth?.enabled || !auth.user) return <Navigate to="/settings/preferences" replace />;
  if (auth.user.role === "viewer") return <Navigate to="/settings/profile" replace />;
  return <ApiKeys me={auth.user} />;
}

function ApiKeys({ me }: { me: User }) {
  const keys = useQuery({ queryKey: ["api-keys"], queryFn: listApiKeys });
  const [open, setOpen] = useState(false);
  return (
    <div>
      <SectionHeader
        title="API keys"
        description={
          <>
            Apps send traces with a key, in the <code className="font-mono text-foreground">Authorization: Bearer &lt;key&gt;</code> header. A key can
            only send traces: it does not open the app.
          </>
        }
        action={
          <Button variant="primary" size="md" onClick={() => setOpen(true)}>
            <Plus />
            Create key
          </Button>
        }
      />
      {keys.isPending ? (
        <Loader2 className="size-4 animate-spin text-muted" />
      ) : keys.isError ? (
        <FormError message={keys.error.message} />
      ) : keys.data.length === 0 ? (
        <div className="rounded-lg border border-dashed px-6 py-10 text-center">
          <KeyRound className="mx-auto size-5 text-muted" />
          <p className="mt-2 text-[13px] font-medium">No API keys yet</p>
          <p className="mt-1 text-[13px] text-muted">Create one for each app that sends traces.</p>
        </div>
      ) : (
        <div className="overflow-x-auto rounded-lg border">
          <KeyTable keys={keys.data} me={me} />
        </div>
      )}
      <CreateKeyDialog open={open} onOpenChange={setOpen} />
    </div>
  );
}

/** How to use a new key: the Python SDK, which reads it from the environment. */
function KeySnippets({ apiKey, service }: { apiKey: string; service: string }) {
  const origin = window.location.origin;
  const env = `SYMOD_BASE_URL=${origin}
SYMOD_API_KEY=${apiKey}
SYMOD_PROJECT=${service}`;
  const code = `import symod

symod.register()  # reads SYMOD_BASE_URL, SYMOD_API_KEY and SYMOD_PROJECT`;
  return (
    <div>
      <p className="mb-1 text-[12px] text-muted">Put these in your app's environment (its .env, or your deployment's variables):</p>
      <Snippet text={env} />
      <p className="mt-3 mb-1 text-[12px] text-muted">
        Then, at startup, with <code className="font-mono">{SDK_INSTALL.replace("pip install ", "")}</code> installed:
      </p>
      <Snippet text={code} />
      <p className="mt-3 text-[12px] text-muted">
        <DocsLink anchor="turn-authentication-on">Another language, or plain OpenTelemetry</DocsLink>: send the key in the{" "}
        <code className="font-mono">Authorization: Bearer</code> header.
      </p>
    </div>
  );
}

function Snippet({ text }: { text: string }) {
  return (
    <div className="relative">
      <pre className="max-h-[22rem] overflow-auto rounded-md border bg-surface p-2.5 pr-10 font-mono text-[12px] leading-5">{text}</pre>
      <div className="absolute top-1 right-1">
        <CopyButton text={text} label="Copy" />
      </div>
    </div>
  );
}

/** Two steps: name the key, then copy it (shown once). */
function CreateKeyDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const qc = useQueryClient();
  const [name, setName] = useState("");
  const create = useMutation({
    mutationFn: () => createApiKey(name.trim()),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["api-keys"] }),
  });
  const close = (o: boolean) => {
    onOpenChange(o);
    if (!o) {
      setName("");
      create.reset();
    }
  };
  const created = create.data;

  return (
    <Dialog
      open={open}
      onOpenChange={close}
      wide={!!created}
      title={created ? "Copy your API key" : "Create an API key"}
      description={created ? undefined : "Name it after the app that will use it, so you know which one to revoke."}
    >
      {created ? (
        <div className="flex flex-col gap-3">
          <div className="flex items-start gap-2 rounded-md border border-accent/30 bg-accent-soft px-3 py-2 text-[13px]">
            <TriangleAlert className="mt-0.5 size-3.5 shrink-0 text-accent" />
            Copy the key for “{created.api_key.name}” now. It will not be shown again.
          </div>
          <div className="flex items-center gap-1 rounded-md border bg-surface py-1 pr-1 pl-2.5">
            <code className="min-w-0 flex-1 truncate font-mono text-[12px]">{created.key}</code>
            <CopyButton text={created.key} label="Copy the key" />
          </div>
          <KeySnippets apiKey={created.key} service={created.api_key.name} />
          <div className="mt-1 flex justify-end">
            <Button variant="primary" size="md" onClick={() => close(false)}>
              Done
            </Button>
          </div>
        </div>
      ) : (
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            create.mutate();
          }}
        >
          <Field label="Name">
            <Input autoFocus value={name} onChange={(e) => setName(e.target.value)} placeholder="for example less-or-more" maxLength={100} required />
          </Field>
          {create.isError && <FormError message={create.error.message} />}
          <div className="flex justify-end gap-2">
            <Button type="button" size="md" onClick={() => close(false)}>
              Cancel
            </Button>
            <Button type="submit" variant="primary" size="md" disabled={create.isPending || !name.trim()}>
              {create.isPending && <Loader2 className="animate-spin" />}
              Create key
            </Button>
          </div>
        </form>
      )}
    </Dialog>
  );
}

/** An admin acts on every key; a member on the keys it created. */
function KeyTable({ keys, me }: { keys: ApiKey[]; me: User }) {
  const now = Date.now();
  return (
    <table className="w-full min-w-[720px] table-fixed border-collapse text-[13px]">
      <thead>
        <tr className="border-b bg-surface text-left text-[11px] font-semibold tracking-wide text-muted uppercase">
          <th className="h-9 pr-3 pl-4">Name</th>
          <th className="h-9 w-36 px-3">Key</th>
          <th className="h-9 w-32 px-3">Created by</th>
          <th className="h-9 w-28 px-3">Created</th>
          <th className="h-9 w-28 px-3">Last used</th>
          <th className="h-9 w-40 pr-4 pl-3" />
        </tr>
      </thead>
      <tbody>
        {keys.map((k) => (
          <tr key={k.id} className={cn("h-10 border-b border-border/60 last:border-b-0", k.revoked_at && "text-muted")}>
            <td className="truncate pr-3 pl-4 font-medium">
              {k.name}
              {k.revoked_at && <span className="ml-2 rounded bg-surface-2 px-1.5 py-0.5 text-[11px] font-normal">Revoked</span>}
            </td>
            <td className="truncate px-3 font-mono text-[12px]">{k.prefix}…</td>
            <td className="truncate px-3">
              {k.created_by === null ? <span className="text-muted italic">deleted account</span> : k.created_by === me.id ? "You" : k.created_by_name}
            </td>
            <td className="px-3">
              <Tooltip content={formatAbsolute(k.created_at)}>
                <span className="text-muted tabular">{formatRelative(k.created_at, now)}</span>
              </Tooltip>
            </td>
            <td className="px-3">
              {k.last_used_at ? (
                <Tooltip content={formatAbsolute(k.last_used_at)}>
                  <span className="text-muted tabular">{formatRelative(k.last_used_at, now)}</span>
                </Tooltip>
              ) : (
                <span className="text-muted">Never</span>
              )}
            </td>
            <td className="pr-4 pl-3 text-right">{(me.role === "admin" || k.created_by === me.id) && <KeyAction apiKey={k} />}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

/** A button that asks for confirmation inline before running its action. */
function ConfirmButton({
  label,
  title,
  action,
  quiet = false,
}: {
  label: string;
  title: string;
  action: () => Promise<unknown>;
  quiet?: boolean;
}) {
  const qc = useQueryClient();
  const [confirming, setConfirming] = useState(false);
  const m = useMutation({
    mutationFn: action,
    onSuccess: () => {
      setConfirming(false);
      return qc.invalidateQueries({ queryKey: ["api-keys"] });
    },
  });
  if (!confirming)
    return (
      <Button size="sm" variant="ghost" className={quiet ? "text-muted" : undefined} onClick={() => setConfirming(true)}>
        {label}
      </Button>
    );
  return (
    <span className="inline-flex items-center gap-1">
      {m.isError && <ErrorIcon message={m.error.message} />}
      <Button size="sm" variant="ghost" onClick={() => setConfirming(false)} disabled={m.isPending}>
        Cancel
      </Button>
      <Button size="sm" className="border-danger/40 text-danger hover:bg-danger-soft" onClick={() => m.mutate()} disabled={m.isPending} title={title}>
        {m.isPending && <Loader2 className="animate-spin" />}
        {label}
      </Button>
    </span>
  );
}

function KeyAction({ apiKey }: { apiKey: ApiKey }) {
  if (!apiKey.revoked_at)
    return (
      <ConfirmButton
        label="Revoke"
        title={`Apps using “${apiKey.name}” will no longer be able to send traces`}
        action={() => revokeApiKey(apiKey.id)}
      />
    );
  return <ConfirmButton label="Delete" title={`Remove “${apiKey.name}” from the list`} action={() => deleteApiKey(apiKey.id)} quiet />;
}

/** An error kept small in a table row: an icon, the message on hover. */
function ErrorIcon({ message }: { message: string }) {
  return (
    <Tooltip content={message}>
      <TriangleAlert className="size-3.5 shrink-0 text-danger" aria-label={message} />
    </Tooltip>
  );
}

/** What each role allows, as told to the account itself. */
const ROLE_HINTS: Record<Role, string> = {
  viewer: "You can see everything, and change nothing but your own profile.",
  member: "You can also create API keys, revoke your own and change settings.",
  admin: "You can also manage every API key and account.",
};

const ROLES: { value: Role; label: string; hint: string }[] = [
  { value: "viewer", label: "Viewer", hint: "reads" },
  { value: "member", label: "Member", hint: "+ API keys" },
  { value: "admin", label: "Admin", hint: "+ users" },
];

export function UserSettings() {
  const auth = useAuth().data;
  if (!auth?.enabled || !auth.user) return <Navigate to="/settings/preferences" replace />;
  if (auth.user.role !== "admin") return <Navigate to="/settings/profile" replace />;
  return <Users me={auth.user} />;
}

function Users({ me }: { me: User }) {
  const users = useQuery({ queryKey: ["users"], queryFn: listUsers });
  const [open, setOpen] = useState(false);
  return (
    <div>
      <SectionHeader
        title="Users"
        description="A viewer reads everything and changes nothing. A member also creates API keys, revokes its own and changes settings. An admin also manages every key and account."
        action={
          <Button variant="primary" size="md" onClick={() => setOpen(true)}>
            <Plus />
            Add user
          </Button>
        }
      />
      {users.isPending ? (
        <Loader2 className="size-4 animate-spin text-muted" />
      ) : users.isError ? (
        <FormError message={users.error.message} />
      ) : (
        <div className="overflow-x-auto rounded-lg border">
          <table className="w-full min-w-[720px] table-fixed border-collapse text-[13px]">
            <thead>
              <tr className="border-b bg-surface text-left text-[11px] font-semibold tracking-wide text-muted uppercase">
                <th className="h-9 pr-3 pl-4">User</th>
                <th className="h-9 w-36 px-3">Role</th>
                <th className="h-9 w-28 px-3">Created</th>
                <th className="h-9 w-14 pr-4 pl-3" />
              </tr>
            </thead>
            <tbody>
              {users.data.map((u) => (
                <UserRow key={u.id} user={u} self={u.id === me.id} />
              ))}
            </tbody>
          </table>
        </div>
      )}
      <AddUserDialog open={open} onOpenChange={setOpen} />
    </div>
  );
}

type UserAction = "reset" | "toggle" | "delete";

function UserRow({ user: u, self }: { user: User; self: boolean }) {
  const qc = useQueryClient();
  const [action, setAction] = useState<UserAction | null>(null);
  const role = useMutation({
    mutationFn: (r: Role) => updateUser(u.id, { role: r }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["users"] }),
  });
  return (
    <tr className={cn("h-11 border-b border-border/60 last:border-b-0", u.disabled && "text-muted")}>
      <td className="pr-3 pl-4">
        <div className="flex min-w-0 items-center gap-2">
          <span className="min-w-0 truncate">
            <span className="font-medium">{u.name || u.username}</span>
            {u.name && <span className="ml-2 text-muted">{u.username}</span>}
          </span>
          {self && <span className="shrink-0 rounded bg-surface-2 px-1.5 py-0.5 text-[11px]">You</span>}
          {u.disabled && <span className="shrink-0 rounded bg-surface-2 px-1.5 py-0.5 text-[11px]">Disabled</span>}
        </div>
      </td>
      <td className="px-3">
        {self ? (
          ROLES.find((r) => r.value === u.role)?.label
        ) : (
          <span className="inline-flex items-center gap-1.5">
            <Select
              ariaLabel={`Role of ${u.username}`}
              value={u.role}
              onChange={(v) => role.mutate(v as Role)}
              options={ROLES}
              className="h-7 min-w-28 text-[12px]"
            />
            {role.isError && <ErrorIcon message={role.error.message} />}
          </span>
        )}
      </td>
      <td className="px-3">
        <Tooltip content={formatAbsolute(u.created_at)}>
          <span className="text-muted tabular">{formatRelative(u.created_at, Date.now())}</span>
        </Tooltip>
      </td>
      <td className="pr-4 pl-3 text-right">
        {!self && (
          <Menu
            ariaLabel={`Actions for ${u.username}`}
            trigger={
              <Button size="sm" variant="ghost" className="text-muted">
                <MoreHorizontal />
              </Button>
            }
            items={[
              { label: "Reset password", onSelect: () => setAction("reset") },
              { label: u.disabled ? "Enable" : "Disable", onSelect: () => setAction("toggle") },
              { label: "Delete", onSelect: () => setAction("delete"), danger: true, separated: true },
            ]}
          />
        )}
        {action && <UserActionDialog user={u} action={action} onClose={() => setAction(null)} />}
      </td>
    </tr>
  );
}

/** Confirms an action on an account; a reset then shows the new password once. */
function UserActionDialog({ user: u, action, onClose }: { user: User; action: UserAction; onClose: () => void }) {
  const qc = useQueryClient();
  const m = useMutation({
    mutationFn: async (): Promise<string | null> => {
      if (action === "reset") return (await resetUserPassword(u.id)).password;
      if (action === "toggle") await updateUser(u.id, { disabled: !u.disabled });
      else await deleteUser(u.id);
      return null;
    },
    onSuccess: (password) => {
      qc.invalidateQueries({ queryKey: ["users"] });
      if (password === null) onClose();
    },
  });
  const who = u.name ? `${u.name} (${u.username})` : u.username;
  const text = {
    reset: {
      title: `Reset the password of ${who}?`,
      body: "They get a new password, shown to you once, and are logged out everywhere.",
      confirm: "Reset password",
    },
    toggle: u.disabled
      ? { title: `Enable ${who}?`, body: "They can log in again.", confirm: "Enable" }
      : { title: `Disable ${who}?`, body: "They are logged out and cannot log in. The API keys they created keep working.", confirm: "Disable" },
    delete: { title: `Delete ${who}?`, body: "The account is removed. The API keys they created keep working.", confirm: "Delete" },
  }[action];
  const password = m.data;

  if (password)
    return (
      <PasswordDialog
        open
        onClose={onClose}
        title={`New password for ${u.username}`}
        note="Their old password no longer works and they are logged out everywhere."
        password={password}
      />
    );
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={text.title} description={text.body}>
      {m.isError && <FormError message={m.error.message} />}
      <div className="mt-4 flex justify-end gap-2">
        <Button size="md" onClick={onClose}>
          Cancel
        </Button>
        <Button
          size="md"
          variant={action === "reset" || (action === "toggle" && u.disabled) ? "primary" : undefined}
          className={action === "delete" || (action === "toggle" && !u.disabled) ? "border-danger/40 text-danger hover:bg-danger-soft" : undefined}
          onClick={() => m.mutate()}
          disabled={m.isPending}
        >
          {m.isPending && <Loader2 className="animate-spin" />}
          {text.confirm}
        </Button>
      </div>
    </Dialog>
  );
}

/** A generated password, shown once. */
function PasswordDialog({ open, onClose, title, note, password }: { open: boolean; onClose: () => void; title: string; note: string; password: string }) {
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()} title={title}>
      <PasswordShown note={note} password={password} />
      <div className="mt-4 flex justify-end">
        <Button variant="primary" size="md" onClick={onClose}>
          Done
        </Button>
      </div>
    </Dialog>
  );
}

function PasswordShown({ note, password }: { note: string; password: string }) {
  return (
    <div className="flex flex-col gap-3 text-left">
      <div className="flex items-start gap-2 rounded-md border border-accent/30 bg-accent-soft px-3 py-2 text-[13px]">
        <TriangleAlert className="mt-0.5 size-3.5 shrink-0 text-accent" />
        <span>
          Copy the password now: it will not be shown again. Give it to them; they can change it in Settings → Profile. {note}
        </span>
      </div>
      <div className="flex items-center gap-1 rounded-md border bg-surface py-1 pr-1 pl-2.5">
        <code className="min-w-0 flex-1 truncate font-mono text-[13px]">{password}</code>
        <CopyButton text={password} label="Copy the password" />
      </div>
    </div>
  );
}

/** Two steps: the account, then its generated password (shown once). */
function AddUserDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const qc = useQueryClient();
  const [username, setUsername] = useState("");
  const [name, setName] = useState("");
  const [role, setRole] = useState<Role>("viewer");
  const create = useMutation({
    mutationFn: () => createUser({ username: username.trim(), name: name.trim(), role }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["users"] }),
  });
  const close = (o: boolean) => {
    onOpenChange(o);
    if (!o) {
      setUsername("");
      setName("");
      setRole("viewer");
      create.reset();
    }
  };
  const created = create.data;
  return (
    <Dialog open={open} onOpenChange={close} title={created ? `${created.user.username} is added` : "Add a user"}>
      {created ? (
        <>
          <PasswordShown note="" password={created.password} />
          <div className="mt-4 flex justify-end">
            <Button variant="primary" size="md" onClick={() => close(false)}>
              Done
            </Button>
          </div>
        </>
      ) : (
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            create.mutate();
          }}
        >
          <Field label="Username" hint="Used to log in, for example an email address.">
            <Input autoFocus value={username} onChange={(e) => setUsername(e.target.value)} required maxLength={100} />
          </Field>
          <Field label="Display name" hint="Optional.">
            <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={100} />
          </Field>
          <Field label="Role">
            <Select ariaLabel="Role" value={role} onChange={(v) => setRole(v as Role)} options={ROLES} />
          </Field>
          {create.isError && <FormError message={create.error.message} />}
          <div className="flex justify-end gap-2">
            <Button type="button" size="md" onClick={() => close(false)}>
              Cancel
            </Button>
            <Button type="submit" variant="primary" size="md" disabled={create.isPending || !username.trim()}>
              {create.isPending && <Loader2 className="animate-spin" />}
              Add user
            </Button>
          </div>
        </form>
      )}
    </Dialog>
  );
}
