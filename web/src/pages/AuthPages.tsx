import { useMutation } from "@tanstack/react-query";
import { AlertCircle, Loader2 } from "lucide-react";
import { useState, type FormEvent, type ReactNode } from "react";
import { Navigate, useLocation, useNavigate, useSearchParams } from "react-router";
import { Logo } from "@/components/Layout";
import { Button } from "@/components/ui/button";
import { Field, Input } from "@/components/ui/input";
import { login, setupAdmin } from "@/lib/api";
import { useAuth, useSetAuth } from "@/lib/auth";

/** Where to go after login: the page that sent us here, if it is one of ours. */
function nextPath(params: URLSearchParams) {
  const next = params.get("next") ?? "";
  return next.startsWith("/") && !next.startsWith("//") && !next.startsWith("/login") && !next.startsWith("/setup") ? next : "/dashboard";
}

/** Shows the app when auth is off or the user is logged in; otherwise sends to setup or login. */
export function RequireAuth({ children }: { children: ReactNode }) {
  const auth = useAuth();
  const location = useLocation();
  if (auth.isPending) return <FullPageSpinner />;
  if (auth.isError) return <AuthError message={auth.error.message} />;
  const s = auth.data;
  if (s.enabled && s.setup_required) return <Navigate to="/setup" replace />;
  if (s.enabled && !s.user) {
    const next = location.pathname + location.search;
    return <Navigate to={`/login?next=${encodeURIComponent(next)}`} replace />;
  }
  return <>{children}</>;
}

export function LoginPage() {
  const auth = useAuth();
  const setAuth = useSetAuth();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const m = useMutation({
    mutationFn: () => login(username, password),
    onSuccess: (user) => {
      setAuth({ enabled: true, setup_required: false, user });
      navigate(nextPath(params), { replace: true });
    },
  });

  if (auth.isPending) return <FullPageSpinner />;
  if (auth.data && (!auth.data.enabled || auth.data.user)) return <Navigate to={nextPath(params)} replace />;
  if (auth.data?.setup_required) return <Navigate to="/setup" replace />;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    m.mutate();
  };
  return (
    <AuthCard title="Log in to Symod">
      <form onSubmit={submit} className="flex flex-col gap-4">
        <Field label="Username">
          <Input autoFocus autoComplete="username" value={username} onChange={(e) => setUsername(e.target.value)} required />
        </Field>
        <Field label="Password">
          <Input type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} required />
        </Field>
        {m.isError && <FormError message={m.error.message} />}
        <Button type="submit" variant="primary" size="md" disabled={m.isPending}>
          {m.isPending && <Loader2 className="animate-spin" />}
          Log in
        </Button>
        <p className="text-[12px] text-muted">
          Forgot your password? On the server, run <code className="font-mono text-foreground">symod user set-password &lt;username&gt;</code>.
        </p>
      </form>
    </AuthCard>
  );
}

export function SetupPage() {
  const auth = useAuth();
  const setAuth = useSetAuth();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const [token, setToken] = useState(params.get("token") ?? "");
  const [username, setUsername] = useState("admin");
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [mismatch, setMismatch] = useState(false);
  const m = useMutation({
    mutationFn: () => setupAdmin({ token, username, name, password }),
    onSuccess: (user) => {
      setAuth({ enabled: true, setup_required: false, user });
      navigate("/dashboard", { replace: true });
    },
  });

  if (auth.isPending) return <FullPageSpinner />;
  if (auth.data && !auth.data.enabled) return <Navigate to="/dashboard" replace />;
  if (auth.data && !auth.data.setup_required) return <Navigate to="/login" replace />;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (password !== confirm) {
      setMismatch(true);
      return;
    }
    setMismatch(false);
    m.mutate();
  };
  return (
    <AuthCard title="Create the admin account" subtitle="This account manages Symod and its API keys.">
      <form onSubmit={submit} className="flex flex-col gap-4">
        <Field label="Setup token" hint="Printed in the server log when Symod started (with Docker: docker logs <container>). Filled in when you open the link.">
          <Input
            autoFocus={!token}
            autoComplete="off"
            spellCheck={false}
            className="font-mono text-[12px]"
            value={token}
            // Accept the whole link too: keep only its token.
            onChange={(e) => setToken(e.target.value.trim().replace(/^.*[?&]token=([^&#]*).*$/, "$1"))}
            required
          />
        </Field>
        <Field label="Username" hint="Used to log in. Letters, digits and . _ - @">
          <Input autoComplete="username" value={username} onChange={(e) => setUsername(e.target.value)} required maxLength={64} />
        </Field>
        <Field label="Display name" hint="Optional. Shown in the app.">
          <Input autoComplete="name" value={name} onChange={(e) => setName(e.target.value)} maxLength={100} />
        </Field>
        <Field label="Password" hint="At least 10 characters.">
          <Input type="password" autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} required minLength={10} />
        </Field>
        <Field label="Confirm password">
          <Input type="password" autoComplete="new-password" value={confirm} onChange={(e) => setConfirm(e.target.value)} required />
        </Field>
        {mismatch && <FormError message="The passwords do not match." />}
        {m.isError && <FormError message={m.error.message} />}
        <Button type="submit" variant="primary" size="md" disabled={m.isPending}>
          {m.isPending && <Loader2 className="animate-spin" />}
          Create account
        </Button>
      </form>
    </AuthCard>
  );
}

function AuthCard({ title, subtitle, children }: { title: string; subtitle?: string; children: ReactNode }) {
  return (
    <div className="flex min-h-full items-start justify-center overflow-auto bg-surface p-6 sm:items-center">
      <div className="w-full max-w-sm">
        <div className="mb-6 flex items-center justify-center gap-2">
          <Logo />
          <span className="text-[17px] font-semibold tracking-tight">Symod</span>
        </div>
        <div className="rounded-xl border bg-background p-6 shadow-sm">
          <h1 className="text-[15px] font-semibold">{title}</h1>
          {subtitle && <p className="mt-1 text-[13px] text-muted">{subtitle}</p>}
          <div className="mt-5">{children}</div>
        </div>
      </div>
    </div>
  );
}

export function FormError({ message }: { message: string }) {
  return (
    <div role="alert" className="flex items-start gap-1.5 rounded-md border border-danger/30 bg-danger-soft px-2.5 py-2 text-[13px] text-danger">
      <AlertCircle className="mt-0.5 size-3.5 shrink-0" />
      {message}
    </div>
  );
}

function FullPageSpinner() {
  return (
    <div className="flex h-full items-center justify-center text-muted">
      <Loader2 className="size-5 animate-spin" />
    </div>
  );
}

function AuthError({ message }: { message: string }) {
  return (
    <div className="flex h-full items-center justify-center p-6 text-[13px] text-danger">Could not reach Symod: {message}</div>
  );
}
