import { ciEstimateFromParams } from "@/lib/infrastructure-pricing";
import { AcquisitionVisit } from "@/components/acquisition-visit";
import { MachineIcon } from "@/components/machine-art";
import { Database } from "@/components/ui-icons";
import { infraEstimate, infraRates, infraSizeLabel, infraWorkloads, isInfraWorkload } from "@/lib/pricing-estimate";
import { publicPageMetadata } from "@/lib/seo";
import { PricingHeading, PricingQuestions } from "../pricing-content";
import styles from "../pricing.module.css";
import { PricingCalculator } from "./pricing-calculator";

export const metadata = publicPageMetadata("/pricing/infra", "Infrastructure Pricing — Canter", "Estimate the cost of Linux sandboxes, GitHub Actions runners and VPS hosting. See compute and object storage rates.");

const rates = [
  { label: "Sandboxes", kind: "sandboxes", rate: infraRates.sandboxes, size: infraWorkloads.sandboxes.sizes[0] },
  ...infraWorkloads.ci.sizes.map((size, i) => ({ label: "CI runners", kind: "ci" as const, rate: infraRates.ci[i], size })),
  { label: "VPS", kind: "vps", rate: infraRates.vps, size: infraWorkloads.vps.sizes[0] },
  { label: "Object storage", kind: "objects", rate: infraRates.objects, size: null },
] as const;

export default async function InfrastructurePricingPage({ searchParams }: {
  searchParams: Promise<Partial<Record<"workload" | "size" | "amount" | "instances" | "jobs" | "jobMinutes", string | string[]>>>;
}) {
  const params = await searchParams;
  const { workload, size, amount, instances = "1" } = params;
  const initial = typeof workload === "string" && isInfraWorkload(workload) ? workload : "sandboxes";
  const quote = workload === "ci" && amount === undefined && params.instances === undefined
    ? ciEstimateFromParams(new URLSearchParams(Object.entries(params).flatMap(([key, value]) =>
      [value].flat().map(item => [key, item])))) : null;
  const preset = quote ? { size: quote.runner.id, jobMinutes: String(quote.jobMinutes), jobs: String(quote.jobs) }
    : workload === initial && params.jobs === undefined && params.jobMinutes === undefined && typeof size === "string" && typeof amount === "string"
    && typeof instances === "string" && infraEstimate(initial, size, Number(amount), Number(instances))
    ? { size, amount: String(Number(amount)), instances: String(Number(instances)), perJob: false } : undefined;
  return (
    <>
      <AcquisitionVisit landingPath="/pricing/infra" />
      <PricingHeading infra />
      <PricingCalculator key={initial + JSON.stringify(preset)} initial={initial} preset={preset} />
      <section className={styles.section} aria-labelledby="rates-title">
        <h2 id="rates-title">Resource rates</h2>
        <table className={styles.table}>
          <thead className="sr-only">
            <tr><th scope="col">Resource</th><th scope="col">Billing rate</th></tr>
          </thead>
          <tbody>
            {rates.map(({ label, kind, rate, size }) => (
              <tr key={kind + size?.id}>
                <th scope="row">
                  <span className={styles.resourceLabel}>
                    {kind === "objects" ? <span className={styles.storage}><Database size={18} /></span> : <MachineIcon kind={kind} />}
                    <span>{label}{size && <small>{infraSizeLabel(size)}</small>}</span>
                  </span>
                </th>
                <td>{rate}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>
      <PricingQuestions infra />
    </>
  );
}
