import { buildSDKInstallScript, cliScriptResponse } from "@/lib/cli-install";

export const dynamic = "force-dynamic";

export function GET() {
  return cliScriptResponse(buildSDKInstallScript());
}
