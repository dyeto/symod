import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, KeyRound, Loader2, Monitor, Moon, Plus, SlidersHorizontal, Sun, TriangleAlert, UserRound } from "lucide-react";
import { useState, type FormEvent, type ReactNode } from "react";
import { Navigate, NavLink, Outlet } from "react-router";
import { CopyButton } from "@/components/bits";
import { TopBar } from "@/components/Layout";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Field, Input } from "@/components/ui/input";
import { Tooltip } from "@/components/ui/tooltip";
import { changePassword, createApiKey, deleteApiKey, listApiKeys, revokeApiKey, updateMe, type ApiKey, type User } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { usePrefs, type Theme } from "@/lib/prefs";
import { cn, formatAbsolute, formatRelative } from "@/lib/utils";
import { FormError } from "./AuthPages";

/**
 * Settings: a side menu and the selected section. Profile and API keys exist
 * only with auth on; Preferences always.
 */
export function SettingsLayout() {
  const auth = useAuth().data;
  const authOn = !!(auth?.enabled && auth.user);
  const tabs = [
    ...(authOn
      ? [
          { to: "/settings/profile", label: "Profile", icon: <UserRound /> },
          { to: "/settings/api-keys", label: "API keys", icon: <KeyRound /> },
        ]
      : []),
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
        <Field label="Username" hint="Used to log in. It cannot be changed.">
          <Input value={user.username} disabled />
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
  return <ApiKeys />;
}

function ApiKeys() {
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
          <KeyTable keys={keys.data} />
        </div>
      )}
      <CreateKeyDialog open={open} onOpenChange={setOpen} />
    </div>
  );
}

/** How to use a new key: Python (LangChain) or the standard OTel variables. */
function KeySnippets({ apiKey, service }: { apiKey: string; service: string }) {
  const origin = window.location.origin;
  const snippets = {
    "Python · LangChain": {
      hint: "Put the key in your app's .env:",
      env: `SYMOD_API_KEY=${apiKey}`,
      code: `import os
from opentelemetry.sdk.resources import Resource
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import BatchSpanProcessor
from opentelemetry.exporter.otlp.proto.http.trace_exporter import OTLPSpanExporter
from openinference.instrumentation.langchain import LangChainInstrumentor

provider = TracerProvider(resource=Resource.create({"service.name": ${JSON.stringify(service)}}))
provider.add_span_processor(BatchSpanProcessor(OTLPSpanExporter(
    "${origin}/v1/traces",
    headers={"Authorization": f"Bearer {os.environ['SYMOD_API_KEY']}"},
)))
LangChainInstrumentor().instrument(tracer_provider=provider)`,
    },
    "Any OTel SDK": {
      hint: "Set these variables where your app runs:",
      env: `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=${origin}/v1/traces
OTEL_EXPORTER_OTLP_TRACES_PROTOCOL=http/protobuf
OTEL_EXPORTER_OTLP_HEADERS=Authorization=Bearer%20${apiKey}
OTEL_SERVICE_NAME=${service}`,
      code: "",
    },
  };
  type Tab = keyof typeof snippets;
  const [tab, setTab] = useState<Tab>("Python · LangChain");
  const s = snippets[tab];
  return (
    <div>
      <div className="mb-2 flex gap-1" role="tablist" aria-label="Snippet">
        {(Object.keys(snippets) as Tab[]).map((t) => (
          <button
            key={t}
            role="tab"
            aria-selected={tab === t}
            onClick={() => setTab(t)}
            className={cn(
              "h-7 cursor-pointer rounded-md px-2.5 text-[12px] font-medium",
              tab === t ? "bg-surface-2 text-foreground" : "text-muted hover:text-foreground",
            )}
          >
            {t}
          </button>
        ))}
      </div>
      <p className="mb-1 text-[12px] text-muted">{s.hint}</p>
      <Snippet text={s.env} />
      {s.code && (
        <>
          <p className="mt-3 mb-1 text-[12px] text-muted">Then, at startup:</p>
          <Snippet text={s.code} />
        </>
      )}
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

function KeyTable({ keys }: { keys: ApiKey[] }) {
  const now = Date.now();
  return (
    <table className="w-full min-w-[600px] table-fixed border-collapse text-[13px]">
      <thead>
        <tr className="border-b bg-surface text-left text-[11px] font-semibold tracking-wide text-muted uppercase">
          <th className="h-9 pr-3 pl-4">Name</th>
          <th className="h-9 w-36 px-3">Key</th>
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
            <td className="pr-4 pl-3 text-right"><KeyAction apiKey={k} /></td>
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
  action: () => Promise<void>;
  quiet?: boolean;
}) {
  const qc = useQueryClient();
  const [confirming, setConfirming] = useState(false);
  const m = useMutation({
    mutationFn: action,
    onSuccess: () => qc.invalidateQueries({ queryKey: ["api-keys"] }),
  });
  if (!confirming)
    return (
      <Button size="sm" variant="ghost" className={quiet ? "text-muted" : undefined} onClick={() => setConfirming(true)}>
        {label}
      </Button>
    );
  return (
    <span className="inline-flex items-center gap-1">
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
