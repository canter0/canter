"use client";

import dynamic from "next/dynamic";
import { ArrowLeft, ArrowRight, ArrowUp, Camera, Check, ChevronRight, X } from "@/components/ui-icons";
import { useEffect, useLayoutEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { emptyProfile, prepareProfilePhoto } from "@/lib/account-profile";
import { canterFetch, agentIsConnected, type AccountProfile, type Authority, type Product } from "@/lib/canter-api";
import { quicknavItems } from "@/lib/quicknav-items";
import { pullControl } from "./control-pull";
import { MachineIcon } from "./machine-art";
import { AccountAvatar } from "./account-avatar";
import { SetupWorkspacePreview } from "./setup-workspace-preview";
import { AgentPermissions, permissionName, sameAuthority } from "./agent-permissions";
import { PricingControls, estimate, type Example } from "./setup-pricing";
import { useRequestScope } from "./use-request-scope";
import { useWorkspace } from "./workspace-context";
import { WorkspaceIcon } from "./workspace-icon";
import styles from "./workspace-setup.module.css";

const EntrySlide = dynamic(() => import("./entry-slide"), { ssr: false });
const steps = ["profile", "photo", "agents", "connect", "products", "pricing", "ready"] as const;
const suggestedProducts = { sandboxes: true, ci: true };
const revealOrder = Object.keys(suggestedProducts);
export type SetupStep = typeof steps[number];

const questions = {
  profile: "Welcome to Canter. What should we call you?",
  photo: "Would you like to add a profile photo?",
  agents: "When can your agents make changes?",
  connect: "Want to connect your own coding agent?",
  products: "Which products do you want in the sidebar?",
  pricing: "Try an example to see how prices compare.",
  ready: "You’re ready. What would you like to build?",
};

function Reply({ text }: { text: string }) {
  return <>{text.split(" ").map((word, i) => <span key={i} style={{ animationDelay: 32 * i + "ms" }}>{word} </span>)}</>;
}

function ProductPicker({ products, toggle, disabled }: {
  products: Product[]; toggle: (product: Product) => void; disabled: boolean;
}) {
  const items = quicknavItems(products.map(product => ({ ...product, enabled: true })));
  return <div className={styles.products}>
    {products.map(product => {
      const item = items.find(item => item.label === product.name);
      return <button type="button" role="switch" aria-checked={product.enabled} aria-label={product.name}
        key={product.id} data-product-choice={item?.href} disabled={disabled || product.alwaysOn} onClick={() => toggle(product)}>
        {product.id === "sandboxes" || product.id === "ci" ?
          <span className={styles.productArt}><MachineIcon kind={product.id} /></span> :
          <WorkspaceIcon name={item?.wren ? "wrens" : item?.icon ?? "agent"} width={23} height={23} />}
        <strong>{product.name}</strong>
        {product.alwaysOn ? <small>Always on</small> : <i aria-hidden />}
      </button>;
    })}
  </div>;
}

export function WorkspaceSetup({ step, onStep, onOpen, busy, children }: {
  step: SetupStep; onStep: (next: SetupStep) => void; onOpen: (swept: boolean) => void;
  busy: boolean; children: ReactNode;
}) {
  const { data, resources, retry, updateProfile, connectAgent } = useWorkspace();
  const { account, workspace } = data;
  const { signal } = useRequestScope();
  const heading = useRef<HTMLHeadingElement>(null);
  const thread = useRef<HTMLDivElement>(null);
  const [answers, setAnswers] = useState<Partial<Record<SetupStep, { question: string; response: string }>>>({});
  const connected = data.installations?.find(agent => agent.harness !== "canter-hosted" && agentIsConnected(agent));
  const photoInput = useRef<HTMLInputElement>(null);
  const [name, setName] = useState<string>();
  const [photo, setPhoto] = useState<string>();
  const [edits, setEdits] = useState<Record<string, boolean>>({});
  const [revealed, setRevealed] = useState(revealOrder.length);
  const [grant, setGrant] = useState<Authority>();
  const [example, setExample] = useState<Example>({ type: "ci", units: 20 });
  const [error, setError] = useState("");
  const [working, setWorking] = useState<"photo" | "save" | null>(null);
  const [confirmOff, setConfirmOff] = useState(false);
  const disabled = busy || !!working;
  const owner = workspace.role === "owner";
  const index = steps.indexOf(step);
  const existingName = account.profile?.username || "";
  const username = name?.trim().toLowerCase() || existingName;
  const authority = grant ?? workspace.agentAuthority;
  // A disabled experimental product must not be re-enabled by the preview’s
  // "always on" handling, even when an older API returns it in the catalog.
  const catalog = (data.products ?? []).filter(product => product.id !== "wrens" || product.enabled);
  const products = catalog.map(product => ({ ...product, enabled: product.alwaysOn || (edits[product.id] ?? product.enabled) }));
  const pending = revealOrder.slice(revealed);
  const visibleProducts = pending.length ? products.map(product =>
    !product.alwaysOn && pending.includes(product.id) ? { ...product, enabled: false } : product
  ) : products;
  const changes = catalog.filter(product => !product.alwaysOn && edits[product.id] !== undefined && edits[product.id] !== product.enabled);
  const turningOff = changes.filter(product => !edits[product.id]).map(product => product.name);
  const changeProducts = owner && changes.length > 0 && resources.products.loaded && !resources.products.error;
  const revealing = step === "products" && pending.length > 0 && resources.products.loaded && !resources.products.error;
  const blockSubmit = disabled || (revealing && changeProducts);
  const changePermissions = owner && !sameAuthority(authority, workspace.agentAuthority);
  const changeProfile = step === "profile" ? username !== existingName : step === "photo" && !!photo;
  const previewAccount = { ...account, profile: { ...emptyProfile, ...account.profile, username } };
  const previewPhoto = photo ? "data:image/png;base64," + photo : undefined;

  useLayoutEffect(() => {
    const question = heading.current;
    const log = thread.current;
    if (!question || !log) return;
    question.focus({ preventScroll: true });
    // Show the whole new turn when it fits. On a shorter screen anchor its
    // question instead of scrolling past it and the first permission options.
    log.scrollTop += question.getBoundingClientRect().top - log.getBoundingClientRect().top - 10;
  }, [step]);

  // Let the rows settle, then overlap the two strokes. Only the preview is
  // timed, so a tap can finish the reveal without a timer changing the draft.
  useEffect(() => {
    if (!revealing) return;
    const timer = window.setTimeout(() => setRevealed(revealed + 1), revealed === 0 ? 480 : 320);
    return () => window.clearTimeout(timer);
  }, [revealing, revealed]);

  function go(next: SetupStep, response?: string) {
    if (response !== undefined) setAnswers(current => ({ ...current, [step]: response ? { question, response } : undefined }));
    setError("");
    setName(undefined);
    setPhoto(undefined);
    const suggest = owner && step === "connect" && next === "products";
    setEdits(suggest ? suggestedProducts : {});
    setRevealed(suggest && !window.matchMedia("(prefers-reduced-motion: reduce)").matches ? 0 : revealOrder.length);
    setGrant(undefined);
    setConfirmOff(false);
    onStep(next);
  }

  async function prepare(file?: File) {
    if (!file || disabled) return;
    const scope = signal();
    setWorking("photo");
    setError("");
    try {
      const image = await prepareProfilePhoto(file);
      if (!scope.aborted) setPhoto(image);
    } catch (cause) {
      if (!scope.aborted) setError(cause instanceof Error ? cause.message : "Couldn’t read that photo.");
    } finally {
      if (!scope.aborted) setWorking(null);
    }
  }

  async function advance(event: FormEvent) {
    event.preventDefault();
    if (blockSubmit || step === "ready") return;
    if (step === "products" && changeProducts && turningOff.length && !confirmOff) {
      setConfirmOff(true);
      return;
    }
    const scope = signal();
    if (scope.aborted) return;
    const base = "/workspaces/" + encodeURIComponent(workspace.id);
    setError("");
    setWorking("save");
    try {
      if (changeProfile) {
        if (username !== existingName && !/^[a-z0-9][a-z0-9_]{2,31}$/.test(username)) {
          setError("Use 3–32 letters, numbers or underscores. Start with a letter or number.");
          return;
        }
        const profile = await canterFetch<AccountProfile>("/me/profile", {
          method: "PATCH", signal: scope,
          body: JSON.stringify({ username: username === existingName ? undefined : username, avatarData: photo }),
        });
        if (scope.aborted) return;
        updateProfile(profile);
      } else if (step === "products" && changeProducts) {
        for (const { id } of changes) {
          await canterFetch(base + "/products/" + encodeURIComponent(id), { method: edits[id] ? "PUT" : "DELETE", signal: scope });
          if (scope.aborted) return;
        }
        retry();
      } else if (step === "agents" && changePermissions) {
        await canterFetch(base + "/agent-settings", { method: "PATCH", body: JSON.stringify({ authority }), signal: scope });
        if (scope.aborted) return;
        retry();
      }
      const reply = step === "profile" ? username && "@" + username
        : step === "photo" ? (photo || account.profile?.avatarVersion ? "Use this photo" : "")
        : step === "agents" ? permissionName(authority)
        : step === "connect" ? (connected?.name || "")
        : step === "products" ? products.filter(product => product.enabled).map(product => product.name).join(" and ")
        : estimate(example).summary;
      go(steps[index + 1], reply || "");
    } catch (cause) {
      if (scope.aborted) return;
      setError(cause instanceof Error ? cause.message : "Couldn’t save your changes. Try again.");
      if (step === "products") { setConfirmOff(false); retry(); }
    } finally {
      if (!scope.aborted) setWorking(null);
    }
  }

  const previous = steps[index - 1];
  const productsAction = confirmOff ? "Confirm changes" : "Save products";
  const question = step === "photo" && existingName ? "Nice to meet you, @" + existingName + ". Want to add a photo?"
    : step === "connect" && connected ? connected.name + " is connected. Want to add another agent?"
    : questions[step];
  const action = step === "profile" && changeProfile ? "Save username"
    : step === "photo" && changeProfile ? "Save photo"
    : step === "products" && changeProducts ? productsAction
    : step === "agents" && changePermissions ? "Save permissions" : "Next";
  const pickPhoto = () => photoInput.current?.click();
  const next = () => go(steps[index + 1], "");
  return (
    <div className={styles.setup} data-step={step} onPointerDownCapture={pullControl}>
      <header className={styles.header}>
        <span className="wordmark">canter</span>
        <button type="button" aria-label="Skip setup" title="Skip setup" disabled={disabled} onClick={() => onOpen(false)}>
          <X size={17} aria-hidden />
        </button>
      </header>
      <SetupWorkspacePreview step={step} account={previewAccount} photo={previewPhoto} authority={authority}
        products={visibleProducts} connected={connected} example={example} onPhoto={pickPhoto}
        onConnect={owner && !changePermissions ? connectAgent : undefined} disabled={disabled} />
      <form className={styles.chat} onSubmit={advance}>
        <div className={styles.thread} data-setup-thread ref={thread}>
          <div className={styles.turns}>
            {previous && answers[previous] && <div key={previous} className={styles.history}>
              <p>{answers[previous].question}</p>
              <span>{previous === "photo" && <AccountAvatar account={account} size={30} />}{answers[previous].response}</span>
            </div>}
            <div key={step} className={styles.turn}>
              <h1 ref={heading} tabIndex={-1}><Reply text={question} /></h1>
              <div className={styles.options}>
                {step === "photo" && <div className={styles.photoPicker}>
                  <input type="file" ref={photoInput} hidden aria-label="Profile photo" accept="image/png,image/jpeg,image/webp"
                    onChange={event => { void prepare(event.target.files?.[0]); event.target.value = ""; }} />
                  <button type="button" className={styles.photo} disabled={disabled} onClick={pickPhoto}>
                    {photo ? <AccountAvatar account={previewAccount} size={29} preview={previewPhoto} /> : <Camera size={18} aria-hidden />}
                    {working === "photo" ? "Preparing…" : photo || account.profile?.avatarVersion ? "Change photo" : "Choose photo"}
                  </button>
                  {photo && <button type="button" className={styles.icon} aria-label="Undo photo" disabled={disabled} onClick={() => setPhoto(undefined)}><X size={15} /></button>}
                </div>}
                {step === "agents" && <>
                  <p className={styles.hint}>{owner ? "This applies to new agents and agents using the organization defaults." : "Your organization owner manages these defaults."}</p>
                  <AgentPermissions value={authority} disabled={disabled || !owner} onChange={next => { setGrant(next); setError(""); }} />
                </>}
                {step === "connect" && <>
                  <p className={styles.hint}>{owner ? "Paste a prompt into your agent’s chat, then review its access here." : "Your organization owner can connect agents."}</p>
                  {owner && <button type="button" className={styles.connect} onClick={connectAgent} disabled={disabled}>
                    <WorkspaceIcon name="agent" width={18} height={18} />{connected ? "Connect another agent" : "Connect your agent"}<ChevronRight size={16} />
                  </button>}
                </>}
                {step === "products" && <>
                  <p className={styles.hint} role="status">
                    {confirmOff && turningOff.length > 0
                      ? `Hide ${turningOff.join(" and ")} for everyone? Using a product restores its shortcut.`
                      : owner ? "These shortcuts change for everyone in this workspace." : "Your organization owner chooses these shortcuts."}
                  </p>
                  {resources.products.error ? <p role="alert">Couldn’t load products. <button type="button" onClick={retry}>Try again</button></p>
                    : !resources.products.loaded ? <p role="status">Loading products…</p>
                    : !catalog.length ? <p>No optional products available.</p>
                    : <ProductPicker products={visibleProducts} disabled={disabled || !owner} toggle={product => {
                      setRevealed(revealOrder.length);
                      setEdits({ ...edits, [product.id]: !product.enabled });
                      setConfirmOff(false);
                      setError("");
                    }} />}
                </>}
                {step === "pricing" && <PricingControls example={example} update={setExample} />}
                {step === "ready" && children}
              </div>
            </div>
          </div>
        </div>
        <div className={styles.footer}>
          {error && <p role="alert" className={styles.error}>{error}</p>}
          {step === "profile" ? <div className={styles.composer}>
            <span aria-hidden>@</span>
            <input aria-label="Username" placeholder="Your username" value={name ?? existingName} maxLength={32}
              disabled={disabled} autoComplete="off" autoCapitalize="none" spellCheck={false} autoCorrect="off"
              onChange={event => { setName(event.target.value.replace(/^@/, "")); setError(""); }} />
            {changeProfile && <button type="button" className={styles.icon} aria-label="Continue without saving username" onClick={next} disabled={disabled}><ChevronRight size={17} /></button>}
            <button type="submit" aria-label={action} title={action} className={styles.send} disabled={disabled}>
              {changeProfile ? <ArrowUp size={19} /> : <ArrowRight size={18} />}
            </button>
          </div> : <div className={styles.actions}>
            <button type="button" className={styles.icon} disabled={disabled} onClick={() => go(previous)} aria-label="Back" title="Back">
              <ArrowLeft size={18} />
            </button>
            {step !== "ready" ? <>
              {(step === "products" || (action !== "Next" && step !== "photo")) &&
                <button type="button" className={styles.discard} disabled={disabled} onClick={next}
                  inert={action === "Next"} aria-hidden={action === "Next" || undefined}>Keep current</button>}
              <button type="submit" className={styles.next} disabled={blockSubmit}>
                {step === "products" ? <>
                  <span className={styles.productLabel} aria-hidden={changeProducts}><span>Next<ArrowRight size={16} /></span></span>
                  <span className={styles.productLabel} aria-hidden={!changeProducts}><span>{working === "save" ? "Saving…" : productsAction}<Check size={16} /></span></span>
                </> : <>{working === "save" ? "Saving…" : action}{action === "Next" ? <ArrowRight size={16} /> : <Check size={16} />}</>}
              </button>
            </> : <div className={styles.slide}><EntrySlide onOpen={onOpen} disabled={disabled} /></div>}
          </div>}
        </div>
      </form>
    </div>
  );
}
