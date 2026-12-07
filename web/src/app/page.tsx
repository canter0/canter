import Link from "next/link";
import { AgentCarousel } from "@/components/agent-carousel";
import { AgentOnboardingPrompt } from "@/components/agent-onboarding-prompt";
import { DitherBackground } from "@/components/dither-background";
import { HeroProducts } from "@/components/hero-products";
import { LandingCapabilities } from "@/components/landing-capabilities";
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
          <section className={styles.hero} aria-labelledby="home-headline">
            <DitherBackground className={styles.background} />
            <h1 id="home-headline" className={styles.headline}>
              <span className="sr-only">Infrastructure you can talk to: servers, sandboxes, and CI.</span>
              <span aria-hidden="true" data-motion="reveal"><HeroProducts /></span>
              <span className={styles.accent} aria-hidden="true" data-motion="reveal" data-motion-delay="70">you can talk to.</span>
            </h1>
            <p className={styles.description} data-motion="reveal" data-motion-delay="120">
              <span>Deploy and manage your apps through Canter or your own agent.</span>
              {" "}<span>Review the plan, approve changes, and see what’s running.</span>
            </p>
            <div className={styles.start} data-motion="reveal" data-motion-delay="170">
              <Link href="/create-account" className={styles.startButton}>
                Get started with Canter
                <svg className={styles.startArrow} width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                  <path d="M6 18 18 6M6 6h12v12" />
                </svg>
              </Link>
            </div>
            <AgentOnboardingPrompt />
          </section>
          <AgentCarousel />
          <LandingCapabilities />
          <LandingWorkloads />
          <LandingInfrastructurePricing />
          <LandingFAQ />
          <LandingGetStarted />
        </main>
        <LandingFooter />
      </div>
    </div>
  );
}
