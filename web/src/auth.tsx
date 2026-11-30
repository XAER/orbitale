import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from "react";
import { api } from "./api";

export interface AuthStatus {
  enabled: boolean;
  setupRequired?: boolean;
  authenticated?: boolean;
}

interface AuthCtx {
  status: AuthStatus | null;
  error: string | null;
  refresh: () => Promise<void>;
}

const Ctx = createContext<AuthCtx>({
  status: null,
  error: null,
  refresh: async () => undefined,
});

/** Admin session state shared by every page that edits something. */
export function AuthProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<AuthStatus | null>(null);
  const [error, setError] = useState<string | null>(null);
  const refresh = useCallback(async () => {
    try {
      setStatus(await api<AuthStatus>("GET", "/api/v1/auth"));
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }, []);
  useEffect(() => {
    void refresh();
  }, [refresh]);
  return <Ctx.Provider value={{ status, error, refresh }}>{children}</Ctx.Provider>;
}

export function useAuth(): AuthCtx {
  return useContext(Ctx);
}

export async function logout(refresh: () => Promise<void>) {
  await api("POST", "/api/v1/auth/logout").catch(() => undefined);
  await refresh();
}
