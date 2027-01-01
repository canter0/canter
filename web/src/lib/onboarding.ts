export function showOnboarding(complete: boolean | undefined, welcome?: string, compose?: string) {
  return welcome === "1" || (complete === false && compose !== "1");
}

type OnboardingWrite = (path: string, init: { method: "POST"; keepalive: true }) => Promise<unknown>;
export async function completeOnboarding(request: OnboardingWrite): Promise<void> {
  await request("/me/onboarding", { method: "POST", keepalive: true });
}
export async function openWrenOnboarding(request: OnboardingWrite, navigate: (destination: string) => void): Promise<void> {
  await completeOnboarding(request);
  navigate("/app/wrens/new");
}

export type FreeSandboxOffer = {
  available: boolean;
  existing?: { id: string; phase: "ready" | "asleep" };
  freeUsage: { limitSeconds: number; usedSeconds: number; unlimited?: boolean };
  idleSeconds: number;
};

export const freeSandboxPrompt = "Start a free Linux sandbox in my personal workspace.";

export function freeSandboxDetails({ freeUsage, idleSeconds }: FreeSandboxOffer) {
  const allowance = freeUsage.unlimited ? "Unlimited hours" : `${freeUsage.limitSeconds / 3600} hours/month`;
  const idle = idleSeconds % 60 === 0 ? `${idleSeconds / 60} min` : `${idleSeconds}s`;
  return `1 vCPU · 1 GiB RAM · ${allowance} · Sleeps after ${idle} idle`;
}
