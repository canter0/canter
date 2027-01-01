import { useState, useRef, useEffect, type FormEvent, type ReactNode } from "react";
import { Check, Copy, Server, TriangleAlert } from "@/components/ui-icons";
import { CanterSelect } from "@/components/canter-select";
import { MachineArt } from "@/components/machine-art";
import { ProviderIcon } from "@/components/provider-icon";
import { SettingRow } from "@/components/settings-shell";
import { useRequestScope } from "@/components/use-request-scope";
import { canterFetch } from "@/lib/canter-api";
import {
  ciSizeLabel, ciStateText, featureStateText, formatRatePerMinute, freePeriodText, monthlyQuotaText,
  parseCount, parseSpendCapCents, poolStateText, runsOnLabel, sizeSummary, spendCapText,
  type CIOverview,
} from "@/lib/ci";
import styles from "@/components/workspace.module.css";
import settingsStyles from "@/components/settings.module.css";
import productStyles from "../settings/products/products.module.css";
import ci from "./ci.module.css";

export function CiRunners({ overview, loadError = "" }: { overview: CIOverview; loadError?: string }) {
  const { pool, pricing, features } = overview;
  const stale = Boolean(loadError);
  const overrunAvailable = features.some(feature => feature.id === "paid-overrun" && feature.status === "available");
  const [copied, setCopied] = useState("");
  return <div className={ci.narrow}>
    <header className={ci.jobsHeader}><h1>Runners</h1>
      <span className={ci.pool} data-ready={!stale && pool.ready}>{stale ? "Status unavailable" : poolStateText(pool)}</span>
    </header>
    {!pool.ready && <div role="alert" className={ci.warning}>
      <TriangleAlert size={16} />{pool.message || "Jobs can’t start yet. Wait for the pool to be ready before switching required checks."}
    </div>}
    {!stale && pool.ready && <CIStarter overview={overview} />}
    <section className={ci.section}>
      <h2>Runner labels</h2>
      <p>Use an available label as <code>runs-on</code> in your GitHub Actions workflow.</p>
      {pricing.sizes.map(size => {
        const inPool = !pool.sizeIds || pool.sizeIds.includes(size.id);
        return <div key={size.id} className={ci.runner}>
          <Server size={18} />
          <div><code>{runsOnLabel(size)}</code><p>{sizeSummary(size)}{inPool ? "" : " · Not in the active pool"}</p></div>
          {overrunAvailable && <span>{formatRatePerMinute(size.microsPerMinute, pricing.currency)} overrun</span>}
          <CopyValue value={runsOnLabel(size)} label={`Copy runs-on label for ${runsOnLabel(size)}`} action="Copy" selected={copied} onSelect={setCopied} disabled={!pool.ready || stale || !inPool} />
        </div>;
      })}
    </section>
    <details className={ci.disclosure}>
      <summary>Usage and pricing</summary>
      <p>Each job includes {freePeriodText(pricing.freeSecondsPerRun)} free. {monthlyQuotaText(pricing.monthlyMinuteLimit)}</p>
      {overrunAvailable ? <>
        <p>After that, usage is billed by the second if an owner enables paid overrun with pay-as-you-go billing and a monthly cap.</p>
      </> : <p>Jobs stop at the free limit. Queue time does not count.</p>}
    </details>
    {features.length > 0 && <details className={ci.disclosure}><summary>Feature availability</summary>
      {features.map(feature => <SettingRow key={feature.id} title={feature.name} description={feature.description}>{featureStateText(feature.status)}</SettingRow>)}
    </details>}
  </div>;
}

export function CIStarter({ overview }: { overview: CIOverview }) {
  const workflow = overview.starterWorkflow;
  if (!overview.enabled || !overview.pool.ready || !workflow) return null;
  return <div className={ci.starter}>
    <h2>Try one job</h2>
    <p>This test runs for at most five minutes.</p>
    <p>With write access, save this as <code>.github/workflows/try-canter.yml</code> on the default branch of a connected personal test repository.</p>
    <div className={ci.starterBar}><span>Manual run</span><CopyValue key={workflow} label="Copy starter workflow" value={workflow} disabled={false} action="Copy workflow" /></div>
    <pre tabIndex={0} aria-label="Starter workflow"><code>{workflow}</code></pre>
    <p>In GitHub, choose <strong>Actions → Try Canter → Run workflow</strong>. Look for Linux in the job log. Check Recent jobs here for the result. This does not change your existing checks.</p>
  </div>;
}

function CopyValue({ value, label, disabled, action, selected, onSelect }: {
  value: string; label: string; disabled: boolean; action: string; selected?: string; onSelect?: (label: string) => void;
}) {
  const [result, setResult] = useState("");
  const timer = useRef<number>(undefined);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  const visible = selected == null || selected === label ? result : "";
  async function copy() {
    window.clearTimeout(timer.current);
    onSelect?.(label);
    try {
      await navigator.clipboard.writeText(value);
      setResult("Copied");
    } catch { setResult("Copy failed"); }
    timer.current = window.setTimeout(() => setResult(""), 1800);
  }
  return <button type="button" className={ci.copyButton} aria-label={label} disabled={disabled}
    title={disabled ? "Available when the runner pool is ready" : undefined} onClick={copy}>
    {visible === "Copied" ? <Check size={14} /> : <Copy size={14} />}<span aria-live="polite">{visible || action}</span>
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
    <section className={ci.integration}>
      <div className={ci.badge}><MachineArt kind="ci" active={!!installations.length} /></div>
      <div>
        <h2>GitHub Actions</h2>
        {!installations.length && <p>Connect GitHub to choose which repositories can use Canter runners.</p>}
        {installations.map(install => <div className={ci.installRow} key={install.id}>
          <ProviderIcon provider="github" /><strong>{install.owner}</strong>
          <span>{install.repositoryCount} {install.repositoryCount === 1 ? "repository" : "repositories"}</span>
          <span>{ciStateText(install.status)}</span>
        </div>)}
        {connection}
      </div>
    </section>
    {owner && (settings.paidOverrunEnabled || (overview.enabled && installations.length > 0)) && <SettingsForm {...props} overview={overview} settings={settings} pricing={pricing} />}
    {!owner && <section className={ci.section}>
      <h2>Workflow defaults</h2>
      <p>Only workspace owners can change CI settings.</p>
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

function SettingsForm({ base, overview, settings, pricing, overrunReady, cacheReady, onSaved }: SettingsProps & { overview: CIOverview; settings: CIOverview["settings"]; pricing: CIOverview["pricing"] }) {
  const sizes = pricing.sizes;
  const { signal: requestSignal } = useRequestScope();
  const [draft, setDraft] = useState<{ paidOverrunEnabled?: boolean; spendCap?: string; cacheEnabled?: boolean; defaultSize?: string }>({});
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const [saved, setSaved] = useState(false);
  const paused = settings.paidOverrunEnabled && overview.paidOverrunActive === false;
  const paidOverrunEnabled = draft.paidOverrunEnabled ?? settings.paidOverrunEnabled;
  const paidUnavailable = paidOverrunEnabled && (!overrunReady || paused);
  const spendCap = draft.spendCap ?? spendCapText(settings.monthlySpendLimitCents);
  const capInvalid = parseSpendCapCents(spendCap) == null;
  const cacheEnabled = draft.cacheEnabled ?? settings.cacheEnabled;
  const retainFailedMinutes = String(settings.retainFailedMinutes);
  const defaultSize = draft.defaultSize ?? settings.defaultSize;

  async function save(event: FormEvent) {
    event.preventDefault();
    const signal = requestSignal();
    if (pending || signal.aborted) return;
    if (paidUnavailable) {
      setError(paused ? "Paid execution is paused. Turn it off and save before approving a new billing account." : "Paid execution is unavailable. Turn it off before saving CI settings.");
      return;
    }
    const capCents = parseSpendCapCents(spendCap);
    if (capCents == null) return;
    const retain = parseCount(retainFailedMinutes);
    if (retain == null) { setError("Retain failed minutes must be a whole number of minutes."); return; }
    setPending(true);
    setError("");
    setSaved(false);
    try {
      const body = JSON.stringify({
        paidOverrunEnabled, monthlySpendLimitCents: capCents, cacheEnabled, retainFailedMinutes: retain, defaultSize,
        ...(paidOverrunEnabled ? { acceptedRateVersion: pricing.version } : {}),
      });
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
      <p>Each job includes {freePeriodText(pricing.freeSecondsPerRun)} free. {monthlyQuotaText(pricing.monthlyMinuteLimit)}</p>
      {overrunReady && <>
        <p>{sizes.map(size => `${sizeSummary(size)} at ${formatRatePerMinute(size.microsPerMinute, pricing.currency)}`).join(" · ")}. Jobs can run at most {pricing.maxExecutionSeconds ? Math.floor(pricing.maxExecutionSeconds / 3600) : 6} hours.</p>
        <p>Paid execution requires a verified payment method. Each job reserves its maximum cost against the monthly UTC cap when it starts. Lowering the cap or disabling paid execution does not stop jobs already admitted.</p>
      </>}
      {paused && <p role="alert" className={styles.error}>Paid execution is paused. Turn it off and save before approving a new billing account.</p>}
      <div className={settingsStyles.card}>
        <SettingRow title="Paid overrun" description={overrunReady ? "Bill seconds beyond each job’s free period." : paused ? "Paid execution is paused." : "Paid overrun is unavailable. Each job stops at the free execution limit."}>
          <Toggle name="Paid overrun" checked={paidOverrunEnabled} disabled={pending || (!overrunReady && !paidOverrunEnabled) || (paused && draft.paidOverrunEnabled === false)}
            onChange={() => { setDraft(current => ({ ...current, paidOverrunEnabled: !paidOverrunEnabled })); setSaved(false); }} />
        </SettingRow>
        <SettingRow title="Monthly spend cap (USD)" description={!overrunReady ? "This cap does not enable charges." : undefined}>
          <input aria-invalid={capInvalid} aria-describedby={capInvalid ? "cap-error" : undefined} className={ci.cap} aria-label="Monthly spend cap (USD)" inputMode="decimal" value={spendCap} disabled={pending}
            onChange={event => { const spendCap = event.target.value; setDraft(current => ({ ...current, spendCap })); setError(""); setSaved(false); }} />
        </SettingRow>
        {capInvalid && <p role="alert" id="cap-error" className={ci.capError}>Enter a monthly cap between $0.01 and $1,000.00.</p>}
      </div>
    </section>
    <div className={ci.detailActions}>
      <button type="submit" className={styles.primaryButton} disabled={pending || capInvalid || !Object.keys(draft).length || paidUnavailable}>{pending ? "Saving…" : "Save settings"}</button>
      {saved && <span role="status">Saved</span>}
      {error && <p role="alert" className={styles.error}>{error}</p>}
    </div>
  </form>;
}
