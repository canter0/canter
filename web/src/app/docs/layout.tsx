import { RootProvider } from "fumadocs-ui/provider/next";
import type { ReactNode } from "react";
import { DocsLayout } from "fumadocs-ui/layouts/docs";
import { AcquisitionVisit } from "@/components/acquisition-visit";
import { baseOptions } from "@/lib/layout.shared";
import { source } from "@/lib/source";
import styles from "./docs-layout.module.css";

export default function Layout({ children }: { children: ReactNode }) {
  return (
    <RootProvider theme={{ enabled: false }}>
      <AcquisitionVisit landingPath="/docs" />
      <div className={`dark ${styles.shell}`}>
        <DocsLayout
          tree={source.getPageTree()}
          {...baseOptions()}
          containerProps={{ className: styles.frame }}
        >
          {children}
        </DocsLayout>
      </div>
    </RootProvider>
  );
}
