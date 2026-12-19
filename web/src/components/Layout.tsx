import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  Activity,
  Boxes,
  LayoutDashboard,
  FlaskConical,
  Gauge,
  LogOut,
  MessagesSquare,
  Settings,
  PanelLeftClose,
  PanelLeftOpen,
} from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { NavLink, Outlet, useLocation, useNavigate, useSearchParams } from "react-router";
import { displayName, listServices, logout, type User } from "@/lib/api";
import { useAuth, useSetAuth } from "@/lib/auth";
import { usePrefs, useLiveInterval } from "@/lib/prefs";
import { cn } from "@/lib/utils";
import { Select } from "./ui/select";
import { Tooltip } from "./ui/tooltip";

export function Layout() {
  const [collapsed, setCollapsed] = useState(() => localStorage.getItem("symod-sidebar") === "collapsed");
  const toggle = () =>
    setCollapsed((c) => {
      localStorage.setItem("symod-sidebar", c ? "open" : "collapsed");
      return !c;
    });
  // "[" collapses or expands the sidebar, as in Linear or Notion.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null;
      if (e.key !== "[" || e.metaKey || e.ctrlKey || e.altKey || t?.closest("input, textarea, select, [contenteditable]")) return;
      e.preventDefault();
      toggle();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  return (
    <div className="flex h-full overflow-hidden">
      <Sidebar collapsed={collapsed} onToggle={toggle} />
      <main className="flex min-w-0 flex-1 flex-col">
        <Outlet />
      </main>
    </div>
  );
}

function Sidebar({ collapsed, onToggle }: { collapsed: boolean; onToggle: () => void }) {
  const { search } = useLocation();
  // Keep the selected project when navigating.
  const service = new URLSearchParams(search).get("service");
  const q = service ? `?service=${encodeURIComponent(service)}` : "";
  const auth = useAuth().data;
  const user = auth?.enabled ? auth.user : null;
  return (
    <aside className={cn("flex shrink-0 flex-col border-r bg-surface transition-[width] duration-150", collapsed ? "w-12" : "w-52")}>
      <SidebarHeader collapsed={collapsed} onToggle={onToggle} />
      <nav className="flex flex-1 flex-col gap-0.5 p-2">
        <NavItem to={`/dashboard${q}`} icon={<LayoutDashboard />} label="Dashboard" collapsed={collapsed} />
        <NavItem to={`/traces${q}`} icon={<Activity />} label="Traces" collapsed={collapsed} />
        <NavItem to={`/sessions${q}`} icon={<MessagesSquare />} label="Sessions" collapsed={collapsed} />
        <NavSection label="Evaluation" collapsed={collapsed} />
        <NavItem to={`/scores${q}`} icon={<Gauge />} label="Scores" collapsed={collapsed} />
        <NavItem to={`/experiments${q}`} icon={<FlaskConical />} label="Experiments" collapsed={collapsed} />
      </nav>
      <div className="flex flex-col gap-0.5 border-t p-2">
        <NavItem to="/settings" icon={<Settings />} label="Settings" collapsed={collapsed} />
        {user && (
          <div className="-mx-2 mt-1.5 border-t px-2 pt-1.5">
            <UserRow user={user} collapsed={collapsed} />
          </div>
        )}
      </div>
    </aside>
  );
}

/**
 * Logo and name, with the collapse button on the right. When collapsed, only
 * the logo shows; hovering it turns it into the expand button.
 */
function SidebarHeader({ collapsed, onToggle }: { collapsed: boolean; onToggle: () => void }) {
  const iconButton = "flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-md text-muted hover:bg-surface-2 hover:text-foreground [&_svg]:size-4";
  if (collapsed) {
    return (
      <div className="group flex h-12 items-center justify-center border-b">
        <span className="group-hover:hidden">
          <Logo />
        </span>
        <Tooltip content={<>Expand sidebar <Shortcut>[</Shortcut></>} side="right">
          <button onClick={onToggle} className={cn(iconButton, "hidden group-hover:flex focus-visible:flex")} aria-label="Expand sidebar">
            <PanelLeftOpen />
          </button>
        </Tooltip>
      </div>
    );
  }
  return (
    <div className="flex h-12 items-center gap-2 border-b pr-2 pl-3">
      <Logo />
      <span className="flex-1 text-[15px] font-semibold tracking-tight">Symod</span>
      <Tooltip content={<>Collapse sidebar <Shortcut>[</Shortcut></>} side="bottom">
        <button onClick={onToggle} className={iconButton} aria-label="Collapse sidebar">
          <PanelLeftClose />
        </button>
      </Tooltip>
    </div>
  );
}

function Shortcut({ children }: { children: string }) {
  return <kbd className="ml-1 rounded border bg-background px-1 font-mono text-[10px] text-muted">{children}</kbd>;
}

/** A flow going through an eye. The favicon is the same drawing without the square. */
export function Logo() {
  return (
    <svg viewBox="0 0 32 32" className="size-6 shrink-0" aria-hidden>
      <rect width="32" height="32" rx="8" className="fill-accent" />
      <path
        d="M4 16H28M7.5 11.5Q16 3.5 24.5 11.5M7.5 20.5Q16 28.5 24.5 20.5"
        className="fill-none stroke-accent-foreground"
        strokeWidth="2.3"
        strokeLinecap="round"
      />
      <circle cx="16" cy="16" r="3.6" className="fill-accent-foreground" />
    </svg>
  );
}

/** A small grey title over a group of items; a thin line when collapsed. */
function NavSection({ label, collapsed }: { label: string; collapsed: boolean }) {
  if (collapsed) return <div className="mx-1 my-2 border-t" aria-hidden />;
  return <div className="px-2 pt-4 pb-1 text-[11px] font-semibold tracking-wide text-muted uppercase">{label}</div>;
}

const navBase = "flex h-8 items-center gap-2.5 rounded-md px-2 text-[13px] [&_svg]:size-4 [&_svg]:shrink-0";

function NavItem({ to, icon, label, collapsed, soon }: { to?: string; icon: ReactNode; label: string; collapsed: boolean; soon?: boolean }) {
  const content = (
    <>
      {icon}
      {!collapsed && <span className="flex-1">{label}</span>}
      {!collapsed && soon && <span className="rounded bg-surface-2 px-1.5 text-[10px] text-muted">soon</span>}
    </>
  );
  if (soon || !to) {
    return (
      <Tooltip content={collapsed ? `${label} (soon)` : undefined} side="right">
        <span className={cn(navBase, "cursor-default text-muted/60")}>{content}</span>
      </Tooltip>
    );
  }
  // The tooltip merges its props into its child; NavLink's className is a
  // function, which that merge would break, so the link sits in a span.
  return (
    <Tooltip content={collapsed ? label : undefined} side="right">
      <span className="block">
        <NavLink
          to={to}
          aria-label={collapsed ? label : undefined}
          className={({ isActive }) =>
            cn(navBase, isActive ? "bg-accent-soft font-medium text-foreground [&_svg]:text-accent" : "text-muted hover:bg-surface-2 hover:text-foreground")
          }
        >
          {content}
        </NavLink>
      </span>
    </Tooltip>
  );
}

/** The logged-in user, with the log out button on the right. */
function UserRow({ user, collapsed }: { user: User; collapsed: boolean }) {
  const qc = useQueryClient();
  const setAuth = useSetAuth();
  const navigate = useNavigate();
  const out = useMutation({
    mutationFn: logout,
    onSettled: () => {
      qc.clear();
      setAuth(null);
      navigate("/login", { replace: true });
    },
  });
  const name = displayName(user);
  const logoutButton = (
    <Tooltip content="Log out" side={collapsed ? "right" : "top"}>
      <button
        onClick={() => out.mutate()}
        disabled={out.isPending}
        aria-label="Log out"
        className="flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-md text-muted hover:bg-surface-2 hover:text-foreground [&_svg]:size-4"
      >
        <LogOut />
      </button>
    </Tooltip>
  );
  if (collapsed) {
    return (
      <div className="flex flex-col items-center gap-1 pt-1">
        <Tooltip content={user.name && user.name !== user.username ? `${name} (${user.username})` : name} side="right">
          <span>
            <Avatar user={user} />
          </span>
        </Tooltip>
        {logoutButton}
      </div>
    );
  }
  return (
    <div className="flex items-center gap-2 py-1 pl-1.5">
      <Avatar user={user} />
      <div className="min-w-0 flex-1 leading-tight">
        <div className="truncate text-[13px] font-medium" title={name}>
          {name}
        </div>
        {user.name && user.name !== user.username && (
          <div className="truncate text-[11px] text-muted" title={user.username}>
            {user.username}
          </div>
        )}
      </div>
      {logoutButton}
    </div>
  );
}

function Avatar({ user }: { user: User }) {
  return (
    <span className="flex size-6 shrink-0 items-center justify-center rounded-full bg-accent-soft text-[11px] font-semibold text-accent uppercase">
      {displayName(user).slice(0, 1)}
    </span>
  );
}

/**
 * Page header: breadcrumb on the left, project selector and live indicator on
 * the right. Pages where they mean nothing (Settings) pass plain.
 */
export function TopBar({ children, plain = false }: { children: ReactNode; plain?: boolean }) {
  return (
    <header className="flex h-12 shrink-0 items-center gap-3 border-b px-4">
      {/* min-w-24: the title keeps room; long ones are cut inside. */}
      <div className="flex min-w-24 flex-1 items-center gap-2 text-[13px]">{children}</div>
      {!plain && (
        <>
          <ProjectSelect />
          <LiveToggle />
        </>
      )}
    </header>
  );
}

const ALL = "__all__";

function ProjectSelect() {
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const { data: services = [] } = useQuery({
    queryKey: ["services"],
    queryFn: listServices,
    refetchInterval: useLiveInterval(10_000),
  });
  const current = params.get("service") ?? ALL;
  const total = services.reduce((n, s) => n + s.traces, 0);
  const options = [
    { value: ALL, label: "All projects", hint: total || undefined },
    ...services.map((s) => ({ value: s.name, label: s.name, hint: s.traces })),
  ];
  if (current !== ALL && !services.some((s) => s.name === current)) {
    options.push({ value: current, label: current, hint: 0 });
  }
  return (
    <Select
      ariaLabel="Project"
      value={current}
      options={options}
      icon={<Boxes className="size-3.5 text-muted" />}
      // Gives way first when the bar is short of room, so the page title stays.
      className="w-40 min-w-9 shrink"
      onChange={(v) => {
        // Stay on the dashboard, the Scores pages and the experiment list; from a trace,
        // a session, an experiment or a comparison, go to its list.
        const stay = pathname === "/dashboard" || pathname === "/scores" || pathname.startsWith("/scores/") || pathname === "/experiments";
        const list = pathname.startsWith("/experiments") ? "/experiments" : pathname.startsWith("/sessions") ? "/sessions" : "/traces";
        const page = stay ? pathname : list;
        const next = new URLSearchParams(pathname === page ? params : undefined);
        if (v === ALL) next.delete("service");
        else next.set("service", v);
        const q = next.toString();
        navigate(`${page}${q ? `?${q}` : ""}`);
      }}
    />
  );
}

function LiveToggle() {
  const { live, setLive } = usePrefs();
  return (
    <Tooltip content={live ? "Auto-refresh is on. Click to pause." : "Auto-refresh is paused. Click to resume."}>
      <button
        onClick={() => setLive(!live)}
        aria-pressed={live}
        aria-label={live ? "Live" : "Paused"}
        className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-2 rounded-md border px-2.5 text-[13px] hover:bg-surface-2"
      >
        <span className="relative flex size-2">
          {live && <span className="absolute inline-flex size-full animate-ping rounded-full bg-accent opacity-60" />}
          <span className={cn("relative inline-flex size-2 rounded-full", live ? "bg-accent" : "bg-muted")} />
        </span>
        <span className="hidden sm:inline">{live ? "Live" : "Paused"}</span>
      </button>
    </Tooltip>
  );
}
