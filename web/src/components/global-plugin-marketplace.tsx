"use client";

import Link from "next/link";
import Image from "next/image";
import {useCallback,useEffect,useRef,useState,type FormEvent,type ReactNode} from "react";
import { Check, Plus, Search, X } from "@/components/ui-icons";
import { CanterSelect } from "./canter-select";
import { pullControl } from "./control-pull";
import {useDialog} from "./use-dialog";
import {useRouter,useSearchParams} from "next/navigation";
import {canterFetch} from "@/lib/canter-api";
import {useWrenResource,workBase} from "@/lib/wren-work";
import {pluginStatus,type MarketplacePlugin,type PluginCatalog,type PluginConnection,type PluginTool} from "@/lib/plugin-marketplace";
import {useWorkspace} from "./workspace-context";
import {WorkspaceIcon} from "./workspace-icon";
import styles from "./global-plugin-marketplace.module.css";

function PluginIcon({plugin}:{plugin:MarketplacePlugin}) {
  const [failed,setFailed]=useState(false);
  return plugin.icon&&!failed?<Image unoptimized draggable={false} className={styles.tile} src={plugin.icon} onError={()=>setFailed(true)} alt="" width={40} height={40}/>:<span className={styles.monogram} aria-hidden="true">{plugin.name.slice(0,2)}</span>;
}
export function PluginSheet({ title, onClose, onBack, closeDisabled = false, icon, children }: {
  title: string;
  onClose: () => void;
  onBack?: () => void;
  closeDisabled?: boolean;
  icon?: ReactNode;
  children: ReactNode;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const outside = useRef(false);
  const back = useRef<HTMLButtonElement>(null);
  const hasBack = !!onBack;
  useEffect(() => { if (hasBack) back.current?.focus(); }, [hasBack]);
  const close = useDialog(ref, "[data-dismiss]");
  function dismiss() {
    if (!closeDisabled) close(onClose);
  }
  function onBackdrop({ currentTarget, target, clientX, clientY }: React.MouseEvent<HTMLDialogElement>) {
    const { top, bottom, left, right } = currentTarget.getBoundingClientRect();
    return currentTarget === target && (clientX < left || clientX > right || clientY < top || clientY > bottom);
  }
  return <dialog ref={ref} data-motion-handled data-light className={`dashboard-theme ${styles.drawer}`} aria-label={title}
    onCancel={event => { event.preventDefault(); dismiss(); }}
    onPointerDownCapture={event => { outside.current = onBackdrop(event); pullControl(event); }}
    onClick={event => {
      if (outside.current && onBackdrop(event)) dismiss();
      outside.current = false;
    }}>
    <header className={styles.drawerBar}>
      {onBack && <button ref={back} type="button" aria-label="Back to saved items" onClick={onBack} disabled={closeDisabled}>
        <WorkspaceIcon name="right" width="17" height="17" style={{transform: "rotate(180deg)"}}/>
      </button>}
      {icon && <span className={styles.emblem}>{icon}</span>}
      <h2>{title}</h2>
      <button data-dismiss type="button" aria-label="Close details" onClick={dismiss} disabled={closeDisabled}>
        <WorkspaceIcon name="close" width="16" height="16"/>
      </button>
    </header>
    <div className={styles.body} key={title}>{children}</div>
  </dialog>;
}

function CatalogRow({ plugin, status, onOpen }: { plugin: MarketplacePlugin; status?: string; onOpen: () => void }) {
  return <button type="button" className={styles.row} onClick={onOpen}>
    <PluginIcon plugin={plugin}/>
    <span className={styles.rowMeta}>
      <strong>{plugin.name}</strong>
      <small data-state={status}>{status || plugin.summary || plugin.description}</small>
    </span>
    <WorkspaceIcon name="right" width="14" height="14"/>
  </button>;
}

export function GlobalPluginMarketplace({custom=false}:{custom?:boolean}) {
  const {data}=useWorkspace(),workspace=data?.workspace.id??"",base=workspace?workBase(workspace):"";
  const catalog=useWrenResource<PluginCatalog>(base?`${base}/plugin-marketplace`:"");
  const installed=useWrenResource<{connections:PluginConnection[]}>(base?`${base}/plugins`:"");
  const router=useRouter(),params=useSearchParams(),slug=params.get("plugin")??"";
  const [query,setQuery]=useState(params.get("q")??"");
  const [busy, setBusy] = useState(false);
  const search=useRef<HTMLInputElement>(null);
  function closeSearch(){
    setQuery("");
    if(params.has("q")){
      const next=new URLSearchParams(params);
      next.delete("q");
      router.replace(`/app/customize${next.size?`?${next}`:""}`,{scroll:false});
    }
    search.current?.focus({preventScroll:true});
  }
  const connection=installed.data?.connections.find(item=>item.catalog.slug===slug);
  const plugin=connection?.catalog??catalog.data?.plugins.find(item=>item.slug===slug);
  const term = query.trim().toLowerCase();
  const matches = (item: MarketplacePlugin) => [item.name, item.summary, item.description].some(field => field?.toLowerCase().includes(term));
  const installedSlugs = new Set(installed.data?.connections.map(item => item.catalog.slug));
  const connections = (installed.data?.connections ?? []).filter(item => matches(item.catalog));
  const plugins = (catalog.data?.plugins ?? [])
    .filter(item => !installedSlugs.has(item.slug) && matches(item))
    .sort((a,b) => Number(b.slug === "deepwiki") - Number(a.slug === "deepwiki"));
  const pending = installed.loading || catalog.loading;
  const openedHere = useRef<string | null>(null);
  function navigate(selected: string, isCustom = false) {
    const next = new URLSearchParams();
    if (query) next.set("q", query);
    if (isCustom) next.set("view", "custom");
    else next.set("plugin", selected);
    const href = "/app/customize?" + next;
    // A successful connection replaces its form. Back should never re-submit it.
    if (custom) {
      if (openedHere.current) openedHere.current = href;
      router.replace(href, {scroll: false});
    } else {
      openedHere.current = href;
      router.push(href, {scroll: false});
    }
  }
  function closeSheet() {
    if (openedHere.current === window.location.pathname + window.location.search) {
      openedHere.current = null;
      router.back();
    } else {
      // Deep links have no guarantee that the previous page was the catalog.
      router.replace("/app/customize" + (query ? "?" + new URLSearchParams({q: query}) : ""), {scroll: false});
    }
  }
  return <div className={styles.layout}>
    <header className={styles.head} onPointerDownCapture={pullControl}>
      <h1>Plugins</h1>
      <div className={styles.headActions}>
        <Link href="/app/account/connections" data-pull draggable={false} aria-label="Account connections" title="Account connections"><WorkspaceIcon name="gear" width="18" height="18"/></Link>
        <button type="button" className={styles.add} aria-label="Add custom connection" title="Add custom connection" onClick={()=>navigate("", true)}>
          <Plus size={16} /><span>Add connection</span>
        </button>
      </div>
    </header>
    <div className={styles.search} role="search">
      <button type="button" aria-label="Search plugins" onClick={()=>search.current?.focus()}><Search size={17}/></button>
      <input ref={search} type="search" aria-label="Search plugins" placeholder="Search plugins" value={query}
        onChange={e=>setQuery(e.target.value)} onKeyDown={event=>{
          if(event.key==="Escape"&&!event.nativeEvent.isComposing) {event.preventDefault();closeSearch();}
        }}/>
      {query && <button type="button" aria-label="Clear search" onClick={closeSearch}><X size={16}/></button>}
    </div>
    {installed.error && <p role="alert" className={styles.error}>Couldn’t load your plugins. <button onClick={installed.refresh}>Retry</button></p>}
    {connections.length > 0 && <section className={styles.installed} aria-label="Installed">
      <h2>Installed <span>{connections.length}</span></h2>
      <div className={styles.grid}>{connections.map(item =>
        <CatalogRow key={item.id} plugin={item.catalog} status={pluginStatus(item)} onOpen={()=>navigate(item.catalog.slug)}/>
      )}</div>
    </section>}
    {(plugins.length > 0 || pending || catalog.error || catalog.data?.warning || !connections.length) && <section aria-label="Marketplace">
      <h2>Marketplace{!pending && !!plugins.length && <span>{plugins.length}</span>}</h2>
      {catalog.loading && !catalog.data && <p role="status" className={styles.muted}>Loading marketplace…</p>}
      {catalog.error && <p role="alert" className={styles.error}>Couldn’t load the marketplace. <button onClick={catalog.refresh}>Retry</button></p>}
      {catalog.data?.warning && <p role="status" className={styles.muted}>{catalog.data.warning}</p>}
      {!plugins.length && !connections.length && !pending && catalog.data && !installed.error &&
        <div className={styles.noResults} role="status">
          <WorkspaceIcon name="search" width="24" height="24"/>
          <p>{term ? "No matching plugins" : "No plugins available"}</p>
          {term && <button className={styles.textButton} onClick={closeSearch}>Clear search</button>}
        </div>}
      <div className={styles.grid}>{plugins.map(item =>
        <CatalogRow key={item.slug} plugin={item} onOpen={()=>navigate(item.slug)}/>
      )}</div>
    </section>}
    {slug && !custom && !plugin && !pending && (catalog.data || catalog.error) &&
      <PluginSheet title="Plugin unavailable" onClose={closeSheet}>
        {catalog.error || installed.error
          ? <p role="alert" className={styles.error}>Couldn’t load this plugin. <button onClick={()=>{catalog.refresh();installed.refresh();}}>Retry</button></p>
          : <p role="status" className={styles.muted}>This plugin isn’t in the current catalog.</p>}
      </PluginSheet>}
    {!custom && plugin && !installed.loading &&
      <PluginSheet key={plugin.slug} title={plugin.name} icon={<PluginIcon plugin={plugin}/>} onClose={closeSheet} closeDisabled={busy}>
        <PluginDetail key={`${workspace}:${plugin.slug}`} plugin={plugin} initial={connection} base={base} busy={busy} setBusy={setBusy}
          onChanged={installed.refresh} callbackStatus={params.get("connection")??""}/>
      </PluginSheet>}
    {custom && <PluginSheet title="Custom connection" icon={<WorkspaceIcon name="serverStack" width="23" height="23"/>} onClose={closeSheet} closeDisabled={busy}>
      <CustomPlugin base={base} busy={busy} setBusy={setBusy} onCreated={value=>{installed.refresh();navigate(value.catalog.slug);}}/>
    </PluginSheet>}
  </div>;
}

type SetupState = { busy: boolean; setBusy: (pending: boolean) => void };

function CustomPlugin({base,onCreated,busy,setBusy}:SetupState & {base:string;onCreated:(value:PluginConnection)=>void}){
  const [name,setName]=useState(""),[endpoint,setEndpoint]=useState(""),[error,setError]=useState("");
  async function submit(event:FormEvent){event.preventDefault();if(busy)return;setBusy(true);setError("");try{onCreated(await canterFetch<PluginConnection>(`${base}/plugins`,{method:"POST",body:JSON.stringify({name,endpoint})}));}catch(cause){setError(cause instanceof Error?cause.message:"Couldn’t add this connection.");}finally{setBusy(false);}}
  return <form className={styles.form} onSubmit={submit}><p className={styles.muted}>Add a hosted MCP server. Canter will check whether it needs credentials.</p><label>Name<input required maxLength={100} value={name} onChange={e=>setName(e.target.value)} disabled={busy}/></label><label>Server URL<input type="url" autoCapitalize="none" spellCheck={false} required placeholder="https://example.com/mcp" value={endpoint} onChange={e=>setEndpoint(e.target.value)} disabled={busy}/></label>{error?<p className={styles.error} role="alert">{error}</p>:null}<button className={styles.connect} disabled={busy}>{busy?"Adding…":"Add connection"}</button></form>;
}
const toolLimit = 8;

function ToolSelection({ tools, chosen, onChoose, busy, onEnable }: {
  tools: PluginTool[];
  chosen: string[];
  onChoose: (next: string[]) => void;
  busy: boolean;
  onEnable: () => void;
}) {
  const [filter, setFilter] = useState("");
  const query = filter.trim().toLowerCase();
  const visible = tools.filter(tool => [tool.remoteName, tool.name, tool.description].some(value => value?.toLowerCase().includes(query)));
  const read = visible.filter(tool => tool.impact === "read");
  const write = visible.filter(tool => tool.impact !== "read");
  const atLimit = chosen.length >= toolLimit;

  return <section className={styles.review} aria-label="Review plugin access">
    <div className={styles.reviewTop}>
      <h3>Choose tools</h3>
      <span role="status">{chosen.length} of {toolLimit} selected</span>
    </div>
    <p>Only available in your private chats. Canter asks before making changes.</p>
    {tools.length > toolLimit && <label className={styles.toolSearch}>
      <Search size={15} aria-hidden="true" />
      <input type="text" autoComplete="off" aria-label="Filter tools" placeholder="Find a tool" value={filter}
        onChange={event => setFilter(event.target.value)} />
      {filter && <button type="button" aria-label="Clear tool filter" onClick={() => setFilter("")}><X size={14} /></button>}
    </label>}
    {!visible.length && <p role="status">No matching tools.</p>}
    {([["Read only", read], ["Approval before use", write]] as const).map(([label, options]) =>
      options.length > 0 && <fieldset key={label} className={styles.tools}>
        <legend>{label}</legend>
        {options.map(tool => {
          const checked = chosen.includes(tool.name);
          return <label key={tool.name} className={styles.tool}>
            <span><strong>{tool.remoteName || tool.name}</strong>{tool.description && <small>{tool.description}</small>}</span>
            <input type="checkbox" checked={checked} disabled={busy || (atLimit && !checked)}
              onChange={event => onChoose(event.target.checked ? [...chosen, tool.name] : chosen.filter(name => name !== tool.name))} />
            <Check size={13} strokeWidth={2.5} aria-hidden="true" />
          </label>;
        })}
      </fieldset>)}
    <div className={styles.enable}>
      {atLimit && tools.length > toolLimit && <small>Uncheck a tool to choose another.</small>}
      <button className={styles.connect} disabled={busy || !chosen.length} onClick={onEnable}>
        {busy ? "Enabling…" : "Enable selected tools"}
      </button>
    </div>
  </section>;
}

function PluginDetail({plugin,initial,base,onChanged,callbackStatus,busy,setBusy}:SetupState & {plugin:MarketplacePlugin;initial?:PluginConnection;base:string;onChanged:()=>void;callbackStatus:string}) {
  const [connection,setConnection]=useState(initial),[error,setError]=useState("");
  const [values,setValues]=useState<Record<string,string>>({}),[token,setToken]=useState(""),[tokenForm,setTokenForm]=useState(false);
  const [server,setServer]=useState(plugin.servers.find(item=>item.url)?.name??"");
  const [tools,setTools]=useState<PluginTool[]>([]),[chosen,setChosen]=useState<string[]>([]);
  const [clientID,setClientID]=useState(""),[registration,setRegistration]=useState("");
  const [editing,setEditing]=useState(false);
  const [toolsLoaded,setToolsLoaded]=useState(false);
  const inputs=plugin.inputs,hosted=plugin.servers.filter(item=>item.url),supported=hosted.length>0;
  const refreshTools=useCallback((id:string,signal?:AbortSignal)=>canterFetch<{connection:PluginConnection;tools:PluginTool[]}>(`${base}/plugins/${encodeURIComponent(id)}`,{signal}).then(result=>{
    if(signal?.aborted)return;
    setConnection(result.connection);setToolsLoaded(true);setTools(result.tools??[]);setChosen((result.tools??[]).slice(0,toolLimit).map(item=>item.name));
  }),[base]);
  useEffect(()=>{if(!initial?.id)return;const controller=new AbortController();refreshTools(initial.id,controller.signal).catch(cause=>{if(!controller.signal.aborted)setError(cause.message);});return()=>controller.abort();},[initial?.id,refreshTools]);
  const save=async(value:PluginConnection)=>{setConnection(value);onChanged();if(value.state==="review")await refreshTools(value.id);};
  async function action(task:()=>Promise<void>){if(busy)return;setBusy(true);setError("");try{await task();}catch(cause){setError(cause instanceof Error?cause.message:"Couldn’t complete setup.");}finally{setBusy(false);setToken("");}}
  async function configure(current=connection){
    if(!current)return;
    const result=await canterFetch<PluginConnection>(`${base}/plugins/${current.id}/configure`,{method:"POST",body:JSON.stringify({revision:current.revision,server,values,token})});
    setValues({});setEditing(false);await save(result);
  }
  async function install(){
    await action(async()=>{
      const value=await canterFetch<PluginConnection>(`${base}/plugins`,{method:"POST",body:JSON.stringify({slug:plugin.slug})});await save(value);
      if(value.state==="installed"&&value.enabled&&!inputs.some(item=>item.required&&!item.default)&&hosted.length===1)await configure(value);
    });
  }
  function submit(event:FormEvent){event.preventDefault();void action(()=>configure());}
  async function authorize(){
    if(!connection)return;
    await action(async()=>{
      const result=await canterFetch<{authorizationUrl?:string;clientRegistrationRequired?:boolean;redirectUrl?:string}>(`${base}/plugins/${connection.id}/authorize`,{method:"POST",body:JSON.stringify({revision:connection.revision,clientId:clientID})});
      if(result.clientRegistrationRequired){setRegistration(result.redirectUrl??"");return}
      if(result.authorizationUrl){const url=new URL(result.authorizationUrl);if(url.protocol!=="https:"&&url.hostname!=="localhost"&&url.hostname!=="127.0.0.1")throw new Error("Invalid sign-in URL.");window.location.assign(url.href);}
    });
  }
  const post=(suffix:string,body:Record<string,unknown>={})=>action(async()=>{if(connection)await save(await canterFetch<PluginConnection>(`${base}/plugins/${connection.id}/${suffix}`,{method:"POST",body:JSON.stringify({revision:connection.revision,...body})}));});
  const setup=connection?.enabled&&(connection.state==="installed"||editing);
  return <>
    <p className={styles.muted}>{plugin.description || plugin.summary}</p>
    {error?<p role="alert" className={styles.error}>{error}</p>:null}
    {callbackStatus&&callbackStatus!=="connected"?<p role="alert" className={styles.error}>{callbackStatus==="cancelled"?"Sign-in was cancelled. You can try again.":"Sign-in did not finish. Try connecting again."}</p>:null}
    {plugin.notice?<p className={styles.muted}>{plugin.notice}</p>:null}
    {!supported?<p className={styles.muted}>This plugin requires a local runtime. Its hosted connection is not available in Canter.</p>:!connection?<button className={styles.connect} disabled={busy} onClick={install}>{busy?"Installing…":"Install for me"}</button>:null}
    {connection&&!connection.enabled?<button className={styles.connect} disabled={busy} onClick={()=>action(async()=>save(await canterFetch<PluginConnection>(`${base}/plugins/${connection.id}`,{method:"PATCH",body:JSON.stringify({revision:connection.revision,enabled:true})})))}>Enable plugin</button>:null}
    {setup?<form className={styles.form} onSubmit={submit}>
      {hosted.length>1?<div className={styles.field}>Connection
        <CanterSelect ariaLabel="Connection" value={server} disabled={busy} onChange={setServer}
          options={hosted.map(item=>({value:item.name,label:item.name}))}/>
      </div>:null}
      {inputs.map(field=><label key={field.name}><span>{field.label||field.name}{!field.required?<span className={styles.muted}> · Optional</span>:null}</span><input type={field.sensitive?"password":"text"} autoComplete="off" required={field.required} disabled={busy} maxLength={4096} value={values[field.name]??field.default??""} onChange={event=>setValues(current=>({...current,[field.name]:event.target.value}))}/>{field.help?<small>{field.help}</small>:null}</label>)}
      {plugin.steps?.length?<ol>{plugin.steps.map((step,index)=><li key={index}>{step}</li>)}</ol>:null}
      <button className={styles.connect} disabled={busy}>{busy?"Checking connection…":"Continue"}</button>
    </form>:null}
    {connection?.enabled&&connection.state==="needs_auth"&&!editing?<div className={styles.form}>
      <p className={styles.muted}>Connect your {plugin.name} account to continue.</p>
      {registration?<><label>OAuth client ID<input required value={clientID} onChange={e=>setClientID(e.target.value)} disabled={busy}/></label><p className={styles.muted}>Register this redirect URL with the provider:</p><code className={styles.code}>{registration}</code></>:null}
      <button className={styles.connect} disabled={busy||!!registration&&!clientID} onClick={authorize}>{busy?"Connecting…":`Sign in to ${plugin.name}`}</button>
      <button className={styles.textButton} disabled={busy} onClick={()=>{setTokenForm(value=>!value);setToken("");}} aria-expanded={tokenForm}>Use an API token<WorkspaceIcon name="down" width="13" height="13"/></button>
      {tokenForm?<form onSubmit={event=>{event.preventDefault();void post("credential",{token});}}><label>API token<input type="password" required autoComplete="new-password" minLength={8} maxLength={4096} value={token} onChange={e=>setToken(e.target.value)} disabled={busy}/></label><button className={styles.connect} disabled={busy}>Connect</button></form>:null}
      {inputs.length>0?<button className={styles.textButton} disabled={busy} onClick={()=>setEditing(true)}>Edit setup fields</button>:null}
      <small>Your connection stays personal. Other people in the room can’t use it.</small>
    </div>:null}
    {connection?.enabled && connection.state === "review" && !editing && (
      tools.length > 0
        ? <ToolSelection tools={tools} chosen={chosen} busy={busy} onChoose={setChosen} onEnable={() => void post("activate", { tools: chosen })} />
        : !error && <p role="status" className={styles.muted}>{toolsLoaded ? "No tools found on this server." : "Loading tools…"}</p>
    )}
    {connection?.enabled&&connection.state==="ready"&&!editing?<section className={styles.form}><p role="status" className={styles.connected}><WorkspaceIcon name="check" width="16" height="16"/>Connected</p><p className={styles.muted}>Available in your private chats. Canter asks before each change.</p><button className={styles.textButton} disabled={busy} onClick={()=>post("retry")}>Manage tool access</button></section>:null}
    {connection?.enabled&&(connection.state==="failed"||connection.state==="checking")&&!editing?<div className={styles.form}><p role="alert">{connection.failure||"The previous connection check did not finish."}</p><button className={styles.connect} disabled={busy} onClick={()=>post("retry")}>Retry connection</button><button className={styles.textButton} disabled={busy} onClick={()=>setEditing(true)}>Edit setup</button></div>:null}
    {connection?.enabled && <ConfirmRemoval label="Disconnect and remove access" disabled={busy}
      onConfirm={()=>action(async()=>save(await canterFetch<PluginConnection>(`${base}/plugins/${connection.id}`,{method:"DELETE",body:JSON.stringify({revision:connection.revision})})))}/>}
    <details className={styles.advanced}>
      <summary>Advanced<WorkspaceIcon name="down" width="14" height="14"/></summary><dl><dt>Source</dt><dd><a href={plugin.source} target="_blank" rel="noreferrer">View manifest ↗</a></dd>{plugin.homepage?<><dt>Website</dt><dd><a href={plugin.homepage} target="_blank" rel="noreferrer">Open ↗</a></dd></>:null}<dt>Version</dt><dd>{plugin.revision}</dd><dt>Connections</dt><dd>{plugin.servers.map(server=>server.name).join(", ")||"None"}</dd></dl></details>
  </>;
}

export function ConfirmRemoval({ label, disabled, onConfirm }: {label: string; disabled: boolean; onConfirm: () => void}) {
  const [confirming, setConfirming] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  function reset() {
    setConfirming(false);
    requestAnimationFrame(() => trigger.current?.focus({preventScroll:true}));
  }
  return confirming ? <div className={styles.confirm} role="group" aria-label={label}
    onKeyDown={event => { if (event.key === "Escape") {event.preventDefault(); event.stopPropagation(); reset();} }}>
    <span>{label}?</span>
    <button type="button" className={styles.textButton} disabled={disabled} ref={cancel} onClick={reset}>Cancel</button>
    <button type="button" className={styles.destructive} disabled={disabled} onClick={onConfirm}>Confirm</button>
  </div> : <button ref={trigger} type="button" className={styles.textButton} disabled={disabled}
    onClick={() => {setConfirming(true); requestAnimationFrame(()=>cancel.current?.focus());}}>{label}</button>;
}
