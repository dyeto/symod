import "./index.css";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter, Navigate, Route, Routes } from "react-router";
import { Layout } from "./components/Layout";
import { TooltipProvider } from "./components/ui/tooltip";
import { PrefsProvider } from "./lib/prefs";
import { LoginPage, RequireAuth, SetupPage } from "./pages/AuthPages";
import { DashboardPage } from "./pages/DashboardPage";
import { ComparePage, ExperimentPage, ExperimentsPage } from "./pages/ExperimentsPage";
import { ScorePage, ScoresPage } from "./pages/ScoresPage";
import { SessionPage } from "./pages/SessionPage";
import { SessionsPage } from "./pages/SessionsPage";
import { ApiKeySettings, PreferencesSettings, ProfileSettings, SettingsIndex, SettingsLayout, UserSettings } from "./pages/SettingsPage";
import { TracePage } from "./pages/TracePage";
import { TracesPage } from "./pages/TracesPage";

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 2_000,
      refetchOnWindowFocus: true,
    },
  },
});

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <PrefsProvider>
        <TooltipProvider delayDuration={300}>
          <BrowserRouter>
            <Routes>
              <Route path="login" element={<LoginPage />} />
              <Route path="setup" element={<SetupPage />} />
              <Route
                element={
                  <RequireAuth>
                    <Layout />
                  </RequireAuth>
                }
              >
                <Route index element={<Navigate to="/dashboard" replace />} />
                <Route path="dashboard" element={<DashboardPage />} />
                <Route path="traces" element={<TracesPage />} />
                <Route path="traces/:id" element={<TracePage />} />
                <Route path="sessions" element={<SessionsPage />} />
                <Route path="sessions/:id" element={<SessionPage />} />
                <Route path="scores" element={<ScoresPage />} />
                <Route path="scores/:name" element={<ScorePage />} />
                <Route path="experiments" element={<ExperimentsPage />} />
                <Route path="experiments/compare" element={<ComparePage />} />
                <Route path="experiments/*" element={<ExperimentPage />} />
                <Route path="settings" element={<SettingsLayout />}>
                  <Route index element={<SettingsIndex />} />
                  <Route path="profile" element={<ProfileSettings />} />
                  <Route path="api-keys" element={<ApiKeySettings />} />
                  <Route path="users" element={<UserSettings />} />
                  <Route path="preferences" element={<PreferencesSettings />} />
                </Route>
                <Route path="*" element={<Navigate to="/dashboard" replace />} />
              </Route>
            </Routes>
          </BrowserRouter>
        </TooltipProvider>
      </PrefsProvider>
    </QueryClientProvider>
  </StrictMode>,
);
