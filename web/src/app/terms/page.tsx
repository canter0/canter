import { LegalDocument } from "@/components/legal-document";
import { publicPageMetadata } from "@/lib/seo";

export const metadata = publicPageMetadata("/terms", "Terms of Service — Canter", "The terms for using Canter’s website, hosting, sandboxes, CI, APIs and agents.");

export default function TermsPage() {
  return <LegalDocument document="terms" />;
}
