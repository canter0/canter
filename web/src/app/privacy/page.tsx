import { LegalDocument } from "@/components/legal-document";
import { publicPageMetadata } from "@/lib/seo";

export const metadata = publicPageMetadata("/privacy", "Privacy Policy — Canter", "How Canter handles your personal information.");

export default function PrivacyPage() {
  return <LegalDocument document="privacy" />;
}
