import type { NextRequest } from "next/server";
import { NextResponse } from "next/server";
import { agentProtocol, llmsSummary } from "@/lib/llms";
import { publicOrigin } from "@/lib/public-origin";

export const dynamic = "force-dynamic";

export function GET(request: NextRequest) {
  const origin = publicOrigin(request);
  return new NextResponse(`${llmsSummary(origin)}\n${agentProtocol(origin)}`, {
    headers: {
      "Content-Type": "text/plain; charset=utf-8",
      "Cache-Control": "public, max-age=300, must-revalidate",
    },
  });
}
