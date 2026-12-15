import { useQuery } from "@tanstack/react-query";
import { Activity, Boxes, LayoutDashboard, FlaskConical, MessagesSquare, Monitor, Moon, Sun, PanelLeftClose, PanelLeftOpen } from "lucide-react";
import { useState, type ReactNode } from "react";
import { NavLink, Outlet, useLocation, useNavigate, useSearchParams } from "react-router";
import { listServices } from "@/lib/api";
import { usePrefs, useLiveInterval, type Theme } from "@/lib/prefs";
import { cn } from "@/lib/utils";
import { Select } from "./ui/select";
import { Tooltip } from "./ui/tooltip";

export function Layout() {
  const [collapsed, setCollapsed] = useState(() => localStorage.getItem("symod-sidebar") === "collapsed");
  const toggle = () => {
    localStorage.setItem("symod-sidebar", collapsed ? "open" : "collapsed");
    setCollapsed(!collapsed);
  };
  return (
    <div className="flex h-full">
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
  return (
    <aside
      className={cn(
        "flex shrink-0 flex-col border-r bg-surface transition-[width] duration-150",
        collapsed ? "w-12" : "w-52",
      )}
    >
      <div className="flex h-12 items-center gap-2 border-b px-3">
        <Logo />
        {!collapsed && <span className="text-[15px] font-semibold tracking-tight">Symod</span>}
      </div>
      <nav className="flex flex-1 flex-col gap-0.5 p-2">
        <NavItem to={`/dashboard${q}`} icon={<LayoutDashboard />} label="Dashboard" collapsed={collapsed} />
        <NavItem to={`/traces${q}`} icon={<Activity />} label="Traces" collapsed={collapsed} />
        <NavItem to={`/sessions${q}`} icon={<MessagesSquare />} label="Sessions" collapsed={collapsed} />
        <NavItem icon={<FlaskConical />} label="Evals" collapsed={collapsed} soon />
      </nav>
      <div className="flex flex-col gap-1 border-t p-2">
        <ThemeSwitch collapsed={collapsed} />
        <button
          onClick={onToggle}
          className="flex h-7 cursor-pointer items-center gap-2 rounded-md px-2 text-[13px] text-muted hover:bg-surface-2 hover:text-foreground [&_svg]:size-4"
          aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
        >
          {collapsed ? <PanelLeftOpen /> : <PanelLeftClose />}
          {!collapsed && "Collapse"}
        </button>
      </div>
    </aside>
  );
}

function Logo() {
  return (
    <svg viewBox="0 0 32 32" className="size-6 shrink-0" aria-hidden>
      <rect width="32" height="32" rx="8" className="fill-accent" />
      <path d="M9 11h14M9 16h9M9 21h12" className="stroke-accent-foreground" strokeWidth="2.6" strokeLinecap="round" />
    </svg>
  );
}

function NavItem({ to, icon, label, collapsed, soon }: { to?: string; icon: ReactNode; label: string; collapsed: boolean; soon?: boolean }) {
  const base = "flex h-8 items-center gap-2.5 rounded-md px-2 text-[13px] [&_svg]:size-4 [&_svg]:shrink-0";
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
        <span className={cn(base, "cursor-default text-muted/60")}>{content}</span>
      </Tooltip>
    );
  }
  return (
    <Tooltip content={collapsed ? label : undefined} side="right">
      <NavLink
        to={to}
        className={({ isActive }) =>
          cn(base, isActive ? "bg-accent-soft font-medium text-foreground [&_svg]:text-accent" : "text-muted hover:bg-surface-2 hover:text-foreground")
        }
      >
        {content}
      </NavLink>
    </Tooltip>
  );
}

function ThemeSwitch({ collapsed }: { collapsed: boolean }) {
  const { theme, setTheme } = usePrefs();
  const options: { value: Theme; icon: ReactNode; label: string }[] = [
    { value: "system", icon: <Monitor />, label: "System" },
    { value: "light", icon: <Sun />, label: "Light" },
    { value: "dark", icon: <Moon />, label: "Dark" },
  ];
  if (collapsed) {
    const next = options[(options.findIndex((o) => o.value === theme) + 1) % options.length];
    const cur = options.find((o) => o.value === theme)!;
    return (
      <Tooltip content={`Theme: ${cur.label}`} side="right">
        <button
          onClick={() => setTheme(next.value)}
          className="flex h-7 cursor-pointer items-center justify-center rounded-md text-muted hover:bg-surface-2 hover:text-foreground [&_svg]:size-4"
          aria-label={`Theme: ${cur.label}`}
        >
          {cur.icon}
        </button>
      </Tooltip>
    );
  }
  return (
    <div className="flex rounded-md border bg-background p-0.5" role="radiogroup" aria-label="Theme">
      {options.map((o) => (
        <button
          key={o.value}
          role="radio"
          aria-checked={theme === o.value}
          aria-label={o.label}
          title={o.label}
          onClick={() => setTheme(o.value)}
          className={cn(
            "flex h-6 flex-1 cursor-pointer items-center justify-center rounded text-muted [&_svg]:size-3.5",
            theme === o.value ? "bg-surface-2 text-foreground" : "hover:text-foreground",
          )}
        >
          {o.icon}
        </button>
      ))}
    </div>
  );
}

/** Page header: breadcrumb on the left, project selector and live indicator on the right. */
export function TopBar({ children }: { children: ReactNode }) {
  return (
    <header className="flex h-12 shrink-0 items-center gap-3 border-b px-4">
      <div className="flex min-w-0 flex-1 items-center gap-2 text-[13px]">{children}</div>
      <ProjectSelect />
      <LiveToggle />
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
      onChange={(v) => {
        // Stay on the dashboard or a list; from a trace or a session, go to its list.
        const page = pathname === "/dashboard" ? "/dashboard" : pathname.startsWith("/sessions") ? "/sessions" : "/traces";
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
        className="inline-flex h-7 cursor-pointer items-center gap-2 rounded-md border px-2.5 text-[13px] hover:bg-surface-2"
      >
        <span className="relative flex size-2">
          {live && <span className="absolute inline-flex size-full animate-ping rounded-full bg-accent opacity-60" />}
          <span className={cn("relative inline-flex size-2 rounded-full", live ? "bg-accent" : "bg-muted")} />
        </span>
        {live ? "Live" : "Paused"}
      </button>
    </Tooltip>
  );
}
