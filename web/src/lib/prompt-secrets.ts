const secretPatterns = [
  /-----BEGIN (?:(?:RSA|EC|DSA|OPENSSH|ENCRYPTED|PGP) )?PRIVATE KEY(?: BLOCK)?-----/,
  /(?:^|[^A-Za-z0-9_])(?:canter_pk_[A-Za-z0-9_-]{43}|gh[pousr]_[A-Za-z0-9]{36}|github_pat_[A-Za-z0-9_]{82}|xox[baprs]-[A-Za-z0-9-]{20,})(?![A-Za-z0-9_-])/,
];

export function hasLikelyPromptSecret(draft: string): boolean {
  return secretPatterns.some(pattern => pattern.test(draft));
}
