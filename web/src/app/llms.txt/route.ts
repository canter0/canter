import type { NextRequest } from "next/server";
import { NextResponse } from "next/server";
import { llmsSummary } from "@/lib/llms";
import { publicOrigin } from "@/lib/public-origin";

export const dynamic = "force-dynamic";

export function GET(request: NextRequest) {
  return new NextResponse(llmsSummary(publicOrigin(request)), {
    headers: {
      "Content-Type": "text/plain; charset=utf-8",
      "Cache-Control": "public, max-age=300, must-revalidate",
    },
  });
}
