import { createContext, useContext, useEffect, useState, type ReactNode } from "react";

export type Theme = "system" | "light" | "dark";

interface Prefs {
  theme: Theme;
  setTheme: (t: Theme) => void;
  live: boolean;
  setLive: (v: boolean) => void;
}

const PrefsContext = createContext<Prefs | null>(null);

function stored<T extends string>(key: string, fallback: T): T {
  return (localStorage.getItem(key) as T | null) ?? fallback;
}

export function PrefsProvider({ children }: { children: ReactNode }) {
  const [theme, setThemeState] = useState<Theme>(() => stored("symod-theme", "system"));
  const [live, setLiveState] = useState(() => stored("symod-live", "on") === "on");

  useEffect(() => {
    const media = matchMedia("(prefers-color-scheme: dark)");
    const apply = () =>
      document.documentElement.classList.toggle("dark", theme === "dark" || (theme === "system" && media.matches));
    apply();
    media.addEventListener("change", apply);
    return () => media.removeEventListener("change", apply);
  }, [theme]);

  const value: Prefs = {
    theme,
    setTheme: (t) => {
      localStorage.setItem("symod-theme", t);
      setThemeState(t);
    },
    live,
    setLive: (v) => {
      localStorage.setItem("symod-live", v ? "on" : "off");
      setLiveState(v);
    },
  };
  return <PrefsContext.Provider value={value}>{children}</PrefsContext.Provider>;
}

export function usePrefs(): Prefs {
  const p = useContext(PrefsContext);
  if (!p) throw new Error("usePrefs outside PrefsProvider");
  return p;
}

/** Polling interval for live data, or false when paused. */
export function useLiveInterval(ms = 3000): number | false {
  return usePrefs().live ? ms : false;
}
