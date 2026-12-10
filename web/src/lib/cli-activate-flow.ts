// Shared sanitizers for the CLI activation flow. The request ID is an opaque
// `clr_` reference: base64.RawURLEncoding of 12 random bytes, so exactly 16
// characters from the full URL-safe alphabet. Only the checkout markers the
// hosted card step emits are meaningful.
const FLOW_PATTERN = /^clr_[A-Za-z0-9_-]{16}$/;

// Browser codes and callback states are 32 random bytes in unpadded
// base64url — the same canonical shape the service and CLI enforce.
const SECRET_PATTERN = /^[A-Za-z0-9_-]{43}$/;

export function validCLIFlowID(flow: string): boolean {
  return typeof flow === "string" && FLOW_PATTERN.test(flow);
}

// firstParam rejects duplicate or non-string query values outright; picking an
// element from a duplicated parameter would let one bound flow masquerade as
// another.
function singleParam(value: string | string[] | undefined): string {
  return typeof value === "string" ? value : "";
}

export function sanitizeCLIFlowParams(flow: string | string[] | undefined, checkout: string | string[] | undefined, request: string | string[] | undefined) {
  const flowValue = singleParam(flow);
  const checkoutValue = singleParam(checkout);
  const requestValue = singleParam(request);
  return {
    flow: validCLIFlowID(flowValue) ? flowValue : "",
    checkout: checkoutValue === "return" || checkoutValue === "cancel" ? checkoutValue : "",
    request: validCLIFlowID(requestValue) ? requestValue : "",
  };
}

// trustedCallbackURL validates the literal loopback callback an automatic
// request hands to the bound browser: http to 127.0.0.1 on an explicit high
// port, exactly /cli/callback, exactly one canonical state and code, and
// nothing else — no userinfo, no extra or duplicated parameters, no fragment.
export function trustedCallbackURL(raw: string): string | null {
  try {
    const url = new URL(raw);
    if (url.protocol !== "http:" || url.hostname !== "127.0.0.1") return null;
    if (url.username || url.password || url.hash) return null;
    if (url.port === "" || !/^[0-9]+$/.test(url.port)) return null;
    const port = Number(url.port);
    if (port < 1024 || port > 65535) return null;
    if (url.pathname !== "/cli/callback") return null;
    const states = url.searchParams.getAll("state");
    const codes = url.searchParams.getAll("code");
    if (url.searchParams.size !== 2 || states.length !== 1 || codes.length !== 1) return null;
    if (!SECRET_PATTERN.test(states[0]) || !SECRET_PATTERN.test(codes[0])) return null;
    return url.toString();
  } catch {
    return null;
  }
}
