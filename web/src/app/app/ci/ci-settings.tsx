import { useState, type FormEvent, type ReactNode } from "react";
import { Check, Copy, ExternalLink, Server, TriangleAlert } from "lucide-react";
import { CanterSelect } from "@/components/canter-select";
import { ProviderIcon } from "@/components/provider-icon";
import { SettingRow } from "@/components/settings-shell";
import { useRequestScope } from "@/components/use-request-scope";
import { canterFetch } from "@/lib/canter-api";
import {
  ciSizeLabel, ciStateText, featureStateText, formatRatePerMinute, freePeriodText, monthlyQuotaText,
  parseCount, parseSpendCapCents, poolStateText, runsOnLabel, sizeSummary, spendCapText,
  type CIOverview, type CIPricingSize,
} from "@/lib/ci";
import styles from "@/components/workspace.module.css";
import settingsStyles from "@/components/settings.module.css";
import productStyles from "../settings/products/products.module.css";
import ci from "./ci.module.css";

export function CiRunners({ overview }: { overview: CIOverview }) {
  const { pool, pricing, features } = overview;
  return <div className={ci.narrow}>
    <header className={ci.jobsHeader}><h1>Runners</h1>
      <span className={ci.pool} data-ready={pool.ready}>{poolStateText(pool)}</span>
    </header>
    {!pool.ready && <div role="alert" className={ci.warning}>
      <TriangleAlert size={16} />{pool.message || "Jobs can’t start yet. Wait for the pool to be ready before switching required checks."}
    </div>}
    <section className={ci.section}>
      <h2>Runner labels</h2>
      <p>Use a label as <code>runs-on</code> in your GitHub Actions workflow.</p>
      {pricing.sizes.map(size => <div key={size.id} className={ci.runner}>
        <Server size={18} />
        <div><code>{runsOnLabel(size)}</code><p>{sizeSummary(size)}</p></div>
        <span>{formatRatePerMinute(size.microsPerMinute, pricing.currency)} overrun</span>
        <CopyLabel label={runsOnLabel(size)} disabled={!pool.ready} />
      </div>)}
    </section>
    <details className={ci.disclosure}>
      <summary>Usage and pricing</summary>
      <p>Each job includes {freePeriodText(pricing.freeSecondsPerRun)} free. {monthlyQuotaText(pricing.monthlyMinuteLimit)} After that, usage is billed by the second if an owner enables paid overrun with pay-as-you-go billing and a monthly cap.</p>
      {pricing.sizes.map(size => <p key={size.id}>{sizeSummary(size)} · Canter {formatRatePerMinute(size.microsPerMinute, pricing.currency)} · Blacksmith {formatRatePerMinute(size.blacksmithMicrosPerMinute, pricing.currency)}</p>)}
      {pricing.referenceUrl?.startsWith("https://") && <a className={ci.back} href={pricing.referenceUrl} target="_blank" rel="noreferrer">Blacksmith pricing <ExternalLink size={13} /></a>}
    </details>
    {features.length > 0 && <details className={ci.disclosure}><summary>Feature availability</summary>
      {features.map(feature => <SettingRow key={feature.id} title={feature.name} description={feature.description}>{featureStateText(feature.status)}</SettingRow>)}
    </details>}
  </div>;
}

export function CopyLabel({ label, disabled }: { label: string; disabled: boolean }) {
  const [result, setResult] = useState("");
  async function copy() {
    try {
      await navigator.clipboard.writeText(label);
      setResult("Copied");
    } catch { setResult("Copy failed"); }
    window.setTimeout(() => setResult(""), 1800);
  }
  return <button type="button" className={ci.copyButton} aria-label={`Copy runs-on label for ${label}`} disabled={disabled}
    title={disabled ? "Available when the runner pool is ready" : undefined} onClick={copy}>
    {result === "Copied" ? <Check size={14} /> : <Copy size={14} />}<span aria-live="polite">{result || "Copy"}</span>
  </button>;
}

type SettingsProps = {
  base: string;
  overrunReady: boolean;
  cacheReady: boolean;
  onSaved: (settings: CIOverview["settings"]) => void;
};

export function CiSettings({ overview, owner, connection, ...props }: SettingsProps & {
  overview: CIOverview; owner: boolean; connection: ReactNode;
}) {
  const { settings, pricing, installations } = overview;
  return <div className={ci.narrow}>
    <h1>CI settings</h1>
    <section className={ci.section}>
      <h2>GitHub</h2>
      {installations.map(install => <div className={ci.installRow} key={install.id}>
        <ProviderIcon provider="github" /><strong>{install.owner}</strong>
        <span>{install.repositoryCount} {install.repositoryCount === 1 ? "repository" : "repositories"}</span>
        <span>{ciStateText(install.status)}</span>
      </div>)}
      {connection}
    </section>
    {owner && overview.enabled && installations.length > 0 && <SettingsForm {...props} settings={settings} sizes={pricing.sizes} />}
    {!owner && <section className={ci.section}>
      <h2>Workflow defaults</h2>
      <p>Only organization owners can change CI settings.</p>
      <div className={settingsStyles.card}>
        <SettingRow title="Default runner size">{ciSizeLabel(pricing.sizes, settings.defaultSize)}</SettingRow>
        <SettingRow title="Cache dependencies">{settings.cacheEnabled ? "On" : "Off"}</SettingRow>
        <SettingRow title="Paid overrun">{settings.paidOverrunEnabled ? `$${spendCapText(settings.monthlySpendLimitCents)} monthly cap` : "Off"}</SettingRow>
      </div>
    </section>}
  </div>;
}

function Toggle({ name, checked, disabled, onChange }: { name: string; checked: boolean; disabled: boolean; onChange: () => void }) {
  return <button type="button" role="switch" aria-label={name} aria-checked={checked} className={productStyles.toggle} disabled={disabled} onClick={onChange}>
    <span>{checked ? "On" : "Off"}</span><span className={productStyles.track} aria-hidden="true"><span /></span>
  </button>;
}

function SettingsForm({ base, settings, sizes, overrunReady, cacheReady, onSaved }: SettingsProps & { settings: CIOverview["settings"]; sizes: CIPricingSize[] }) {
  const { signal: requestSignal } = useRequestScope();
  const [draft, setDraft] = useState<{ paidOverrunEnabled?: boolean; spendCap?: string; cacheEnabled?: boolean; defaultSize?: string }>({});
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const [saved, setSaved] = useState(false);
  const paidOverrunEnabled = draft.paidOverrunEnabled ?? settings.paidOverrunEnabled;
  const spendCap = draft.spendCap ?? spendCapText(settings.monthlySpendLimitCents);
  const cacheEnabled = draft.cacheEnabled ?? settings.cacheEnabled;
  const retainFailedMinutes = String(settings.retainFailedMinutes);
  const defaultSize = draft.defaultSize ?? settings.defaultSize;

  async function save(event: FormEvent) {
    event.preventDefault();
    const signal = requestSignal();
    if (pending || signal.aborted) return;
    const capCents = parseSpendCapCents(spendCap);
    if (capCents == null) { setError("Spend cap must be a dollar amount from $0.01 to $1000.00."); return; }
    const retain = parseCount(retainFailedMinutes);
    if (retain == null) { setError("Retain failed minutes must be a whole number of minutes."); return; }
    setPending(true);
    setError("");
    setSaved(false);
    try {
      const body = JSON.stringify({ paidOverrunEnabled, monthlySpendLimitCents: capCents, cacheEnabled, retainFailedMinutes: retain, defaultSize });
      const result = await canterFetch<{ settings: CIOverview["settings"] }>(`${base}/settings`, { method: "PATCH", body, signal });
      if (signal.aborted) return;
      onSaved(result.settings);
      setDraft({});
      setSaved(true);
    } catch (cause) { if (!signal.aborted) setError(cause instanceof Error ? cause.message : "Couldn’t save CI settings."); }
    finally { if (!signal.aborted) setPending(false); }
  }

  return <form onSubmit={save}>
    <section className={ci.section}>
      <h2>Workflow defaults</h2>
      <div className={settingsStyles.card}>
        <SettingRow title="Default runner size">
          <CanterSelect ariaLabel="Default runner size" value={defaultSize} disabled={pending}
            onChange={defaultSize => { setDraft(current => ({ ...current, defaultSize })); setSaved(false); }}
            options={[...sizes.map(size => ({ value: size.id, label: `${size.label} · ${sizeSummary(size)}` })),
              ...(!sizes.some(size => size.id === defaultSize) ? [{ value: defaultSize, label: defaultSize }] : [])]} />
        </SettingRow>
        <SettingRow title="Cache dependencies" description={cacheReady ? "Reuse dependencies between runs." : "Caching isn’t available yet."}>
          <Toggle name="Cache dependencies" checked={cacheEnabled} disabled={pending || !cacheReady}
            onChange={() => { setDraft(current => ({ ...current, cacheEnabled: !cacheEnabled })); setSaved(false); }} />
        </SettingRow>
        <SettingRow title="Failed job retention" description="Retention isn’t available yet.">{retainFailedMinutes} min</SettingRow>
      </div>
    </section>
    <section className={ci.section}>
      <h2>Billing</h2>
      <div className={settingsStyles.card}>
        <SettingRow title="Paid overrun" description={overrunReady ? "Bill seconds beyond each job’s free period." : "Paid overrun isn’t available yet."}>
          <Toggle name="Paid overrun" checked={paidOverrunEnabled} disabled={pending || !overrunReady}
            onChange={() => { setDraft(current => ({ ...current, paidOverrunEnabled: !paidOverrunEnabled })); setSaved(false); }} />
        </SettingRow>
        <SettingRow title="Monthly spend cap (USD)">
          <input className={ci.cap} aria-label="Monthly spend cap (USD)" inputMode="decimal" value={spendCap} disabled={pending}
            onChange={event => { const spendCap = event.target.value; setDraft(current => ({ ...current, spendCap })); setSaved(false); }} />
        </SettingRow>
      </div>
    </section>
    <div className={ci.detailActions}>
      <button type="submit" className={styles.primaryButton} disabled={pending || !Object.keys(draft).length}>{pending ? "Saving…" : "Save settings"}</button>
      {saved && <span role="status">Saved</span>}
      {error && <p role="alert" className={styles.error}>{error}</p>}
    </div>
  </form>;
}
