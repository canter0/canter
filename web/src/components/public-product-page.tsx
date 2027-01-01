import Link from "next/link";
import { productFamily, publicProducts, type PublicProductId } from "@/lib/public-products";
import { publicPageMetadata } from "@/lib/seo";
import { AcquisitionVisit } from "./acquisition-visit";
import { LandingFooter } from "./landing-closing";
import { ProductGuide } from "./product-guide";
import { ProductMachine } from "./product-machine";
import { ProductExamples } from "./product-examples";
import { SiteHeader } from "./site-header";
import { ArrowLeft, ArrowRight, BookOpen } from "./ui-icons";
import home from "@/app/home.module.css";
import styles from "./public-product.module.css";

const guides: Record<PublicProductId, string> = {
  computers: "/docs/sandboxes/computers", "super-sandboxes": "/docs/sandboxes/super-sandboxes",
  "saved-environments": "/docs/sandboxes/saved-environments", vps: "/docs/vps",
  apps: "/docs/vps/updates", ci: "/docs/ci/setup", "ci-workspace": "/docs/ci/runners",
};

const titles = { sandboxes: "Sandboxes", ci: "CI runners", vps: "Virtual private servers" };

export function productMetadata(id: PublicProductId) {
  const product = publicProducts[id];
  const family = productFamily(id);
  const title = family.id === id ? titles[family.kind] : product.label;
  return publicPageMetadata(product.path, `${title} — Canter`, product.description);
}

export function PublicProductPage({ id }: { id: PublicProductId }) {
  const product = publicProducts[id];
  const family = productFamily(id);
  const primary = id === family.id;
  const startHref = `/products/start?product=${id}`;
  const studio = `/app/${family.kind}`;
  return (
    <div className={home.landing}>
      <AcquisitionVisit landingPath={product.path} />
      <div className={home.frame}>
        <SiteHeader sticky getStartedHref={primary ? studio : startHref} />
        <main className={styles.main} data-kind={family.kind}>
          <ProductMachine kind={family.kind} intro={
            <div className={styles.intro}>
              {!primary && <Link className={styles.back} href={publicProducts[family.id].path}>
                <ArrowLeft size={16} />{family.name}
              </Link>}
              <h1 id="product-title">{primary ? titles[family.kind] : product.label}</h1>
              <p>{product.description}</p>
              <div className={home.actions}>
                {primary
                  ? <Link className={home.startButton} href={studio}>Open in Studio <ArrowRight size={17} /></Link>
                  : <a className={home.startButton} href={startHref}>Open in Chat <ArrowRight size={17} /></a>}
                <Link href={guides[id]} className={home.secondary}><BookOpen size={17} />Read docs</Link>
              </div>
            </div>
          }>
            <ProductExamples initial={id} />
          </ProductMachine>
          {primary && <ProductGuide kind={family.kind} />}
        </main>
        <LandingFooter />
      </div>
    </div>
  );
}
