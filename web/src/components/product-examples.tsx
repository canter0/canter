"use client";

import Link from "next/link";
import { useState } from "react";
import { productFamily, publicProducts, type PublicProductId } from "@/lib/public-products";
import { ProductInspector } from "./product-inspector";
import { ArrowRight, MessageCircle } from "./ui-icons";
import styles from "./public-product.module.css";

const examples: Record<PublicProductId, [string, string]> = {
  computers: ["Run tests", "Compare the failing test with the fix, down to the line that changed."],
  "super-sandboxes": ["Run in parallel", "Give each version of Node its own worker and inspect the results side by side."],
  "saved-environments": ["Save a setup", "Wake the computer with your files and packages still in place."],
  ci: ["Inspect a workflow", "Select a job to see its command and output. Each job gets its own free hour."],
  "ci-workspace": ["Find a failure", "Trace a failed check back to its branch and test file."],
  vps: ["Review a deployment", "Check how the web service, database and public endpoint fit together before you approve."],
  apps: ["Check a release", "Follow a request from the public URL to the service and its database."],
};

export function ProductExamples({ initial }: { initial: PublicProductId }) {
  const [current, setCurrent] = useState(initial);
  const family = productFamily(initial);
  return (
    <section className={styles.examples} aria-label={`${family.name} examples`}>
      <div className={styles.tasks}>
        {([family.id, ...family.features] as PublicProductId[]).map(id => (
          <div key={id} className={styles.task}>
            <h2>
              <button type="button" aria-pressed={current === id} onClick={() => setCurrent(id)}>
                {examples[id][0]}<ArrowRight size={23} />
              </button>
            </h2>
            <div className={styles.reveal} inert={id !== current} aria-hidden={id !== current}>
              <div className={styles.detail}>
                <p>{examples[id][1]}</p>
                <div className={styles.links}>
                  <a href={`/products/start?product=${id}`}><MessageCircle size={16} />Ask Canter</a>
                  {id !== initial && <Link href={publicProducts[id].path}>{publicProducts[id].label} <ArrowRight size={16} /></Link>}
                </div>
              </div>
            </div>
          </div>
        ))}
      </div>
      <div className={styles.demo} key={current}><ProductInspector product={current} /></div>
    </section>
  );
}
