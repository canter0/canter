import sizes from "../../../internal/controlplane/vps_sizes.json" with { type: "json" };

export const serverLifetimes = [
  { value: 0, label: "Until I delete it" },
  { value: 3600, label: "1 hour" },
  { value: 21600, label: "6 hours" },
  { value: 86400, label: "1 day" },
  { value: 604800, label: "7 days" },
];

type Machine = { vcpus: number; memoryMiB: number; diskGiB: number };

// These are requested minimums. Only the paired quote describes the actual VM.
export const serverSizes = sizes;

export function serverSizeName(machine: Machine) {
  return serverSizes.find(s => s.vcpus === machine.vcpus &&
    s.memoryMiB === machine.memoryMiB && s.diskGiB === machine.diskGiB)?.name;
}

export function serverSpecs({ vcpus, memoryMiB, diskGiB }: Machine) {
  const memory = memoryMiB < 1024 ? `${memoryMiB} MiB` : `${memoryMiB / 1024} GiB`;
  return `${vcpus} vCPU · ${memory} RAM · ${diskGiB} GiB disk`;
}

type Draft = {
  name: string;
  size: string;
  custom?: Machine;
  region: string;
  forSeconds: number;
};

// An unpaired draft can never include a key or a network. The CLI pairs
// this device separately, then the user reviews the exact price and access.
export function serverDraft(input: Draft, regions: readonly string[]) {
  const name = input.name.trim();
  if (!/^[a-z][a-z0-9-]{0,47}$/.test(name)) {
    throw new Error("Start with a lowercase letter. Use up to 48 lowercase letters, numbers or hyphens.");
  }
  const { forSeconds, region } = input;
  if (regions.length ? !regions.includes(region) : !!region) {
    throw new Error("Choose an available region.");
  }
  const machine = input.size === "Custom" ? input.custom : serverSizes.find(s => s.name === input.size);
  if (!machine) throw new Error("Choose a server size.");
  const { vcpus, memoryMiB, diskGiB } = machine;
  if (![vcpus, memoryMiB, diskGiB, forSeconds].every(Number.isInteger) ||
    vcpus < 1 || vcpus > 32 || memoryMiB < 512 || memoryMiB > 131072 ||
    diskGiB < 10 || diskGiB > 2048 || (forSeconds !== 0 && (forSeconds < 300 || forSeconds > 604800))) {
    throw new Error("Check the machine size and lifetime.");
  }
  return { name, vcpus, memoryMiB, diskGiB, forSeconds, ...(region ? { region } : {}) };
}
