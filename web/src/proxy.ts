import { NextResponse, type NextRequest } from "next/server";

// Server layouts cannot read the current pathname. Forward only the app path
// for the return to sign-in, leaving tokens and draft prompts out of the URL.
export function proxy(request: NextRequest) {
  const headers = new Headers(request.headers);
  headers.set("x-canter-app-path", request.nextUrl.pathname);
  return NextResponse.next({ request: { headers } });
}

export const config = { matcher: "/app/:path*" };
