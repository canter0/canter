import { AcquisitionVisit } from "@/components/acquisition-visit";
import { PricingPlans } from "@/components/pricing-plans";
import { publicPageMetadata } from "@/lib/seo";
import { PricingHeading, PricingQuestions } from "./pricing-content";

export const metadata = publicPageMetadata("/pricing", "Pricing — Canter", "Compare Canter’s pay-as-you-go and Pro plans and see how the monthly usage credit affects your bill.");

export default function PricingPage() {
  return (
    <>
      <AcquisitionVisit landingPath="/pricing" />
      <PricingHeading />
      <PricingPlans />
      <PricingQuestions />
    </>
  );
}
