import { MessageCircle, PanelsTopLeft } from "@/components/ui-icons";
import Link from "next/link";
import { LandingFooter, LandingGetStarted } from "@/components/landing-closing";
import { LandingFAQ } from "@/components/landing-faq";
import { LandingInfrastructurePricing } from "@/components/landing-infrastructure-pricing";
import { LandingWorkloads } from "@/components/landing-workloads";
import { SiteHeader } from "@/components/site-header";
import { AcquisitionVisit } from "@/components/acquisition-visit";
import { JsonLd } from "@/components/json-ld";
import { publicPageMetadata, siteDescription, siteOrigin, siteTitle } from "@/lib/seo";
import styles from "./home.module.css";

export const metadata = publicPageMetadata("/", siteTitle, siteDescription);

const organizationJsonLd = {
  "@context": "https://schema.org",
  "@graph": [
    {
      "@type": "Organization",
      name: "Canter",
      url: siteOrigin,
      sameAs: ["https://x.com/canterdev", "https://github.com/canter0"],
    },
    {
      "@type": "SoftwareApplication",
      name: "Canter",
      applicationCategory: "DeveloperApplication",
      operatingSystem: "Linux, Web",
      offers: {
        "@type": "Offer",
        url: `${siteOrigin}/pricing/infra`,
        description: "2 vCPU / 4 GiB sandboxes from $6.94–$8.33 per 500 awake hours.",
      },
    },
  ],
};

export default function Home() {
  return (
    <div className={styles.landing}>
      <AcquisitionVisit landingPath="/" />
      <JsonLd data={organizationJsonLd} />
      <div className={styles.frame}>
        <SiteHeader sticky />
        <main>
          <LandingWorkloads>
            <div className={styles.intro}>
              <h1 id="home-headline" className={styles.headline}>A computer for your coding agent.</h1>
              <div className={styles.actions}>
                <Link href="/app" className={styles.startButton}><MessageCircle size={17} />Open Chat</Link>
                <Link href="/app/studio" className={styles.secondary}><PanelsTopLeft size={17} />Open Studio</Link>
              </div>
            </div>
          </LandingWorkloads>
          <LandingInfrastructurePricing />
          <LandingFAQ />
          <LandingGetStarted />
        </main>
        <LandingFooter />
      </div>
    </div>
  );
}
