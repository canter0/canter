import type { ReactNode } from "react";
import { DocsLayout } from "fumadocs-ui/layouts/docs";
import { AcquisitionVisit } from "@/components/acquisition-visit";
import { baseOptions } from "@/lib/layout.shared";
import { source } from "@/lib/source";

export default function Layout({ children }: { children: ReactNode }) {
  return (
    <>
      <AcquisitionVisit landingPath="/docs" />
      <div className="dark" style={{ background: "hsl(0, 0%, 7.04%)", minHeight: "100vh" }}>
        <DocsLayout tree={source.getPageTree()} {...baseOptions()}>
          {children}
        </DocsLayout>
      </div>
    </>
  );
}
