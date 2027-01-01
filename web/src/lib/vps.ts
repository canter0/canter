export type VPS = {
  id: string; name: string; phase: string; digest: string; region?: string;
  vcpus: number; memoryMiB: number; diskGiB: number; os: string;
  monthlyCents: number; estimatedCents?: number; forSeconds: number;
  sshCidr: string; sshPublicKey: string; username: string; address: string;
  expiresAt: string | null; hostFingerprint: string; failure: string; deleteRequested?: boolean;
  cliAccess?: boolean; needsDevice?: boolean; deviceFingerprint?: string;
};

export const phaseLabel: Record<string, string> = {
  drafted: "Ready for review", queued: "Waiting to start", creating: "Preparing your server",
  ready: "Ready", failed: "Server failed", deleting: "Deleting server", deleted: "Deleted",
};
export const validServerId = /^vps_[A-Za-z0-9_-]{16}$/;
export const duration = (seconds: number) => seconds % 3600 === 0 ? `${seconds / 3600} hour${seconds === 3600 ? "" : "s"}` : `${Math.round(seconds / 60)} minutes`;
export const cost = (cents: number) => cents < 100 ? `${Number(cents.toFixed(2))}¢` : `$${(cents / 100).toFixed(2)}`;

// A CLI link only changes the pairing prompt. The server decides whether
// a device is paired and whether a quote is ready for review.
export function serverStep(vm: Pick<VPS, "phase" | "deleteRequested" | "needsDevice">, pairingLink: boolean) {
  if (vm.phase === "deleted") return { name: "removed", title: "Server deleted" };
  if (vm.deleteRequested) return { name: "removing", title: "Deletion requested" };
  if (vm.phase === "drafted") {
    if (!vm.needsDevice) return { name: "review", title: "Review your server" };
    return pairingLink
      ? { name: "confirm", title: "Confirm this computer" }
      : { name: "pair", title: "Pair your computer" };
  }
  if (vm.phase === "ready") return { name: "ready", title: "Your server is ready" };
  return { name: "status", title: phaseLabel[vm.phase] ?? vm.phase };
}
