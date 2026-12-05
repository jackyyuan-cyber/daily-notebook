// Which copy of the app this is (env.go): the release app with the real
// notebook, the dev app (`bun run dev`) with its own data, or a test profile.
import { create } from "zustand";
import { isMyGo } from "mygo-runtime";
import { Shell, type Environment } from "../mygo";

export const useEnv = create<{ env: Environment | null }>(() => ({ env: null }));

export async function loadEnv() {
  if (!isMyGo()) return;
  try {
    useEnv.setState({ env: await Shell.environment() });
  } catch {
    // An older Go side: treat as release.
  }
}

/** "开发版", "测试 · preview", or null for the release app. */
export function envLabel(env: Environment | null): string | null {
  if (!env || env.kind === "release") return null;
  return env.kind === "dev" ? "开发版" : `测试 · ${env.profile}`;
}
