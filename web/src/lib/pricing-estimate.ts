import {
  ciRuntimeCost, entrySandboxSize, monthHours, runnerSizes, sandboxRuntimeCost, sandboxSizes,
  vpsMonthly, vpsRuntimeCost, vpsSizes, type Estimate,
} from "./infrastructure-pricing";

export const infraWorkloads = {
  sandboxes: { label: "Sandboxes", sizes: [entrySandboxSize, ...sandboxSizes], defaultAmount: 3000, amountLabel: "Total awake minutes / month", max: 4_800_000 },
  vps: { label: "VPS", sizes: vpsSizes, defaultAmount: monthHours, amountLabel: "Time until deletion", max: monthHours },
  ci: { label: "CI runners", sizes: runnerSizes, defaultAmount: 1000, amountLabel: "Paid minutes / month", max: 1000000 },
};

export type InfraWorkload = keyof typeof infraWorkloads;
export const vpsRuntimeOptions = [24, 168, monthHours];

export function isInfraWorkload(value: string): value is InfraWorkload {
  return Object.hasOwn(infraWorkloads, value);
}

export function infraSizeLabel({ cpu, ram }: { cpu: number; ram: number }) {
  const memory = ram < 1 ? `${ram * 1024} MiB` : `${ram} GiB`;
  return `${cpu} ${cpu === 1 ? "vCPU" : "vCPUs"} · ${memory}`;
}

export const maxInstances = 50;

export function infraEstimateParams(workload: InfraWorkload, size: string, amount: number, instances = 1) {
  const params = new URLSearchParams({ workload, size, amount: String(amount) });
  if (workload === "vps" && instances > 1) params.set("instances", String(instances));
  return params;
}

export function infraEstimateHref(workload: InfraWorkload, size: string, amount: number, instances = 1) {
  return `/pricing/infra?${infraEstimateParams(workload, size, amount, instances)}`;
}

export function infraEstimate(workload: InfraWorkload, sizeId: string, amount: number, instances = 1) {
  const config = infraWorkloads[workload];
  if (!Number.isSafeInteger(amount) || amount < 1 || amount > config.max) return null;
  if (!Number.isSafeInteger(instances) || instances < 1 || instances > (workload === "vps" ? maxInstances : 1)) return null;
  if (workload === "vps" && !vpsRuntimeOptions.includes(amount)) return null;
  const minutes = `${amount.toLocaleString("en-US")} ${workload === "ci" ? "paid" : "awake"} ${amount === 1 ? "minute" : "minutes"}`;
  if (workload === "ci") {
    const size = infraWorkloads.ci.sizes.find(option => option.id === sizeId);
    if (!size) return null;
    return { total: ciRuntimeCost(size, amount), description: `${minutes} per month on CI runners (${infraSizeLabel(size)})` };
  }
  const size = config.sizes.find(option => option.id === sizeId);
  if (!size) return null;
  if (workload === "sandboxes") {
    return { total: sandboxRuntimeCost(size, amount / 60), description: `${minutes} per month across sandboxes (${infraSizeLabel(size)})` };
  }
  return {
    total: vpsRuntimeCost(size, amount * instances),
    description: `${instances} VPS ${instances === 1 ? "instance" : "instances"} (${infraSizeLabel(size)}) for ${amount} hours${instances === 1 ? "" : " each"}`,
  };
}

function usd(amount: number, maximumFractionDigits: number, minimumFractionDigits = 0) {
  return new Intl.NumberFormat("en-US", { style: "currency", currency: "USD", minimumFractionDigits, maximumFractionDigits }).format(amount);
}

export function infraEstimateLabel({ low, high }: Estimate) {
  const digits = Number.isInteger(low) && Number.isInteger(high) ? 0 : low < 0.01 ? 5 : low < 0.1 ? 4 : 2;
  const lowLabel = usd(low, digits, Math.min(2, digits));
  const highLabel = usd(high, digits, Math.min(2, digits));
  return lowLabel === highLabel ? lowLabel : `${lowLabel}–${highLabel}`;
}

export const infraRates = {
  sandboxes: `${infraEstimateLabel(sandboxRuntimeCost(entrySandboxSize, 100))} / 100 awake hours`,
  vps: `From ${infraEstimateLabel(vpsMonthly(vpsSizes[0]))} / 720 hours`,
  ci: runnerSizes.map(size => `${usd(size.perMinute, 4)} / paid minute`),
  objects: "$0.014 / GB / month",
};
