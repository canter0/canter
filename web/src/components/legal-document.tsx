import { readFile } from "node:fs/promises";
import path from "node:path";
import home from "@/app/home.module.css";
import { SiteHeader } from "./site-header";
import { LandingFooter } from "./landing-closing";
import Markdown from "react-markdown";
import styles from "./legal-document.module.css";

export async function LegalDocument({ document }: { document: "privacy" | "terms" }) {
  const text = await readFile(path.join(process.cwd(), "src/content", document + ".md"), "utf8");
  return <div className={home.landing}>
    <SiteHeader />
    <main className={styles.document}>
      <article><Markdown>{text}</Markdown></article>
    </main>
    <LandingFooter />
  </div>;
}
