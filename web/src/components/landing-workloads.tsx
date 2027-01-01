import Link from "next/link";
import type { ReactNode } from "react";
import { productFamilies, publicProducts } from "@/lib/public-products";
import { ArrowRight } from "./ui-icons";
import { LoginShowcase } from "./login-showcase";
import { MachineArt } from "./machine-art";
import { MachineSurface } from "./machine-surface";
import styles from "./landing-workloads.module.css";

export function LandingWorkloads({ children }: { children: ReactNode }) {
  return <>
    <section className={styles.hero} aria-labelledby="home-headline">
      <div className={styles.inner}>{children}</div>
      <div className={styles.preview}><LoginShowcase interactive /></div>
    </section>
    <div id="capabilities" />
    <section className={styles.examples} id="workloads" aria-label="Products">
      {productFamilies.map(({ kind, id, name, summary }) => (
        <article key={id} id={`workload-${kind}`}>
          <Link href={publicProducts[id].path} data-kind={kind} className={styles.product}>
            <MachineSurface className={styles.art}><MachineArt kind={kind} /></MachineSurface>
            <h2>{name}<ArrowRight size={22} /></h2>
            <p>{summary}</p>
          </Link>
        </article>
      ))}
    </section>
  </>;
}
