"use client";

import Link from "next/link";
import {useRouter,useSearchParams} from "next/navigation";
import {operatorDraftKey} from "@/lib/operator-draft-storage";
import {extensionTarget} from "@/lib/wren-knowledge";
import type {Conversation} from "@/lib/operator-api";
import {useWrenResource,workBase} from "@/lib/wren-work";
import type {Wren,WrenRoom} from "@/lib/wrens";
import {AppShell} from "./app-shell";
import {useWorkspace} from "./workspace-context";
import { CodeXml, FileText, Puzzle, Zap } from "./ui-icons";
import {WorkspaceIcon} from "./workspace-icon";
import {WrenExtensionsPanel} from "./wren-extensions-panel";
import {GlobalPluginMarketplace} from "./global-plugin-marketplace";
import styles from "./wren-apps.module.css";
import shell from "./workspace.module.css";
import {CustomizationEditor} from "./customization-editor";
const sections=[["plugins","Plugins"],["skills","Skills"],["hooks","Hooks"],["rules","Rules"]] as const;
const sectionIcons = { plugins: Puzzle, skills: Zap, hooks: CodeXml, rules: FileText };
function CustomizationIcon({ kind }: { kind: keyof typeof sectionIcons }) {
  const Icon = sectionIcons[kind];
  return <Icon size={18} />;
}

export function WrenAppsPage({conversationId,installationId,catalogSlug,app,githubResult}:{conversationId?:string;installationId?:string;catalogSlug?:string;app?:string;githubResult?:string}){
 const {data}=useWorkspace(),router=useRouter(),query=useSearchParams(),workspaceId=data?.workspace.id??"";
 const wrensEnabled=!!data?.products?.some(product=>product.id==="wrens"&&product.enabled);
 const wrens=useWrenResource<{wrens:Wren[]}>(workspaceId&&wrensEnabled?`${workBase(workspaceId)}/wrens`:""),rooms=useWrenResource<{rooms:WrenRoom[]}>(workspaceId&&wrensEnabled?`${workBase(workspaceId)}/rooms`:""),conversations=useWrenResource<{conversations:Conversation[]}>(workspaceId?`${workBase(workspaceId)}/conversations`:"");
 const target=extensionTarget(conversationId,wrens.data?.wrens??[],rooms.data?.rooms??[],conversations.data?.conversations??[],data?.account.id);
 const back=target?.room?{name:target.room.name.replace(/^\s*#\s*/,""),href:`/app/wrens/rooms/${encodeURIComponent(target.room.id)}`}:target?.wren?{name:target.wren.name,href:`/app/wrens/${encodeURIComponent(target.wren.id)}`}:target?.scope.scope==="operator"&&conversationId?{name:target.label.replace(/^Chat ·\s*/,"")||"conversation",href:`/app/conversations/${encodeURIComponent(conversationId)}`}:null;
 function useInChat(prompt:string){
  if(!back||!conversationId)return;
  const key=operatorDraftKey(data?.account.id,workspaceId,conversationId);
  if(key)try{const existing=sessionStorage.getItem(key)??"";sessionStorage.setItem(key,existing.trim()?`${existing.trim()}\n\n${prompt}`:prompt);window.dispatchEvent(new Event("canter-draft"));}catch{/* Nonessential storage. */}
  router.push(back.href);
 }
 // Deep links (a chat, an installation, a source, an account) open the existing
 // management panel; the plain global view is the standalone Plugins browser.
 const management=!!conversationId||!!installationId||!!catalogSlug||!!app||!!githubResult;
 const requested=query.get("view"),section=management?"plugins":sections.find(([key])=>key===requested)?.[0]??"plugins";
 const navigation=<nav className={shell.navigation} aria-label="Customizations">
  <div className={shell.sidebarLabel}>Customizations</div>
  {sections.map(([key,label])=><Link key={key} className={shell.navLink} href={key==="plugins"?"/app/customize":`/app/customize?view=${key}`} aria-label={label} aria-current={section===key?"page":undefined}><CustomizationIcon kind={key}/><span>{label}</span></Link>)}
 </nav>;
 return <AppShell active="Customize" pageTitle="Customize" sidebarContent={navigation}>
  {management?<div className={styles.appsPage}>
   {back?<Link className={styles.pageBack} href={back.href}><WorkspaceIcon name="right" style={{transform:"rotate(180deg)"}} width="14" height="14"/>Back to {back.name}</Link>:null}
   {workspaceId?<WrenExtensionsPanel workspaceId={workspaceId} conversationId={conversationId} installationId={installationId} catalogSlug={catalogSlug} app={app} onUse={back?useInChat:undefined} githubResult={githubResult}/>:null}
  </div>:section==="plugins"?<GlobalPluginMarketplace custom={requested==="custom"}/>:workspaceId?<CustomizationEditor key={`${workspaceId}:${section}`} workspaceId={workspaceId} kind={section==="rules"?"rule":section==="hooks"?"hook":"skill"}/>:null}
 </AppShell>;
}
