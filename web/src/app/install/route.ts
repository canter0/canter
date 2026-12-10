import { buildCLIInstallScript, cliScriptResponse, parseCLIReleaseManifest } from "@/lib/cli-install";

export const dynamic = "force-dynamic";

export function GET() {
  const manifest = parseCLIReleaseManifest(process.env.CANTER_CLI_RELEASES_JSON);
  if (!manifest) {
    return cliScriptResponse("The Canter CLI installer is not configured on this deployment.\n", 503);
  }
  return cliScriptResponse(buildCLIInstallScript(manifest));
}
