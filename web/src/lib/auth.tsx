import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { getAuthStatus, UNAUTHORIZED_EVENT, type AuthStatus, type Role } from "./api";

/** The auth status: whether auth is on, whether setup is needed, and who is logged in. */
export function useAuth() {
  const qc = useQueryClient();
  const query = useQuery({ queryKey: ["auth"], queryFn: getAuthStatus, staleTime: 60_000, retry: 1 });
  // A 401 from any API call means the session ended: check again, so the app shows the login page.
  useEffect(() => {
    const onUnauthorized = () => qc.invalidateQueries({ queryKey: ["auth"] });
    window.addEventListener(UNAUTHORIZED_EVENT, onUnauthorized);
    return () => window.removeEventListener(UNAUTHORIZED_EVENT, onUnauthorized);
  }, [qc]);
  return query;
}

/** The role of the logged-in account; admin when auth is off (no accounts, nothing restricted). */
export function useRole(): Role {
  const auth = useAuth().data;
  return auth?.enabled && auth.user ? auth.user.role : "admin";
}

/** Call after login, setup or logout. */
export function useSetAuth() {
  const qc = useQueryClient();
  return (status: AuthStatus | null) => {
    if (status) qc.setQueryData(["auth"], status);
    else qc.invalidateQueries({ queryKey: ["auth"] });
  };
}
