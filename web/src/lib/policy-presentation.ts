export function policyExpiry(expiresAt: string, now: number, revokedAt?: string) {
  if (revokedAt) return "Revoked";
  const left = Date.parse(expiresAt) - now;
  if (!Number.isFinite(left)) return "Expiry unavailable";
  if (left <= 0) return "Expired";
  const [divisor, unit] = left > 86400000 ? [86400000, "day"] as const
    : left > 3600000 ? [3600000, "hour"] as const
    : left > 60000 ? [60000, "minute"] as const : [1000, "second"] as const;
  const count = Math.ceil(left / divisor);
  return `Expires in ${count} ${unit}${count === 1 ? "" : "s"}`;
}

export function policyBounds(hours: string, cents: string, range?: [string, string]) {
  const whole = (value: string, min: number) => /^\d+$/.test(value) && Number.isSafeInteger(Number(value)) && Number(value) >= min;
  return {
    hours: whole(hours, 1) && Number(hours) <= 8760 ? "" : "Enter 1 to 8,760 whole hours.",
    cents: whole(cents, 0) ? "" : "Enter zero or more whole cents.",
    replicas: !range || (whole(range[0], 1) && whole(range[1], Number(range[0]))) ? ""
      : "Start at one replica or more. The maximum must be at least the minimum.",
  };
}
