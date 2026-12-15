"use client";
import { WrenActionReview } from "./wren-action-review";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import dynamic from "next/dynamic";
import Link from "next/link";
import { MorphLabel, ResponseText } from "./conversation-motion";
export { ResponseText } from "./conversation-motion";
import { surfaceResultName } from "@/lib/surface-result-name";
import { operatorActivity, operatorToolLabel } from "@/lib/operator-activity";
import { operatorWebSources } from "@/lib/operator-web-sources";
import { OperatorSources } from "./operator-sources";
import { turnTimeline } from "@/lib/operator-timeline";
import { turnReviews } from "@/lib/operator-surface-events";
import { isSurface, surfaceKey, surfaceLabels, type Conversation, type OperatorEvent, type OperatorMessage, type OperatorSurface } from "@/lib/operator-api";
import { WrenAppsCard } from "./wren-apps-card";
import { appDiscoverySnapshot } from "@/lib/wren-app-status";
import { OperatorAttachments } from "./operator-attachments";
import { WorkspaceIcon } from "./workspace-icon";
import styles from "./operator-workspace.module.css";

const ConversationReview = dynamic(() => import("./conversation-review").then(module => module.ConversationReview));

export function OperatorMessageContext({ surface, conversations }: { surface?: OperatorSurface | null; conversations: Conversation[] }) {
  if (!surface) return null;
  const title = surface.kind === "conversation" ? conversations.find(item => item.id === surface.id)?.title ?? "Earlier conversation" : surface.path?.split("/").at(-1) ?? surface.repository ?? surface.system ?? (surface.kind === "github" ? "GitHub repositories" : surfaceLabels[surface.kind]);
  const content = <><WorkspaceIcon name={surface.kind === "conversation" ? "message" : surface.kind === "repository" || surface.kind === "github" ? "folder" : surface.kind === "apps" || surface.kind === "app" ? "apps" : "file"} width="13" height="13" /><span>Context</span><strong title={title}>{title}</strong></>;
  return surface.kind === "conversation" && surface.id ? <Link className={styles.messageContext} href={`/app/conversations/${encodeURIComponent(surface.id)}`} aria-label={`Open referenced conversation: ${title}`}>{content}</Link> : <span className={styles.messageContext} aria-label={`Context: ${title}`}>{content}</span>;
}
export function OperatorTurn({ message, answer, events, running, onSelect, conversations, inline, hidePrompt, userOnly, speaker, resultEvents, reviewWorkspace, latest, openView }: {
  resultEvents?: OperatorEvent[]; hidePrompt?: boolean; userOnly?: boolean; speaker?: ReactNode;
  message: OperatorMessage; answer?: OperatorMessage; events: OperatorEvent[]; running: boolean;
  onSelect: (surface: OperatorSurface) => void; conversations: Conversation[]; inline?: ReactNode;
  reviewWorkspace?: string; latest?: boolean; openView?: string;
}) {
  // Mount the log on first use. Keep it through collapse for the grid transition.
  const [log, setLog] = useState<"unopened" | "open" | "closed">("unopened");
  const expanded = log === "open";
  const timeline = useMemo(() => turnTimeline(events), [events]);
  const webSources = useMemo(() => operatorWebSources(events), [events]);
  const hasAnswer = !!answer?.content;
  const activity = useMemo(() => operatorActivity(events, running, hasAnswer), [events, running, hasAnswer]);
  const label = useActivityLabel(activity.label, running);
  const reviews = reviewWorkspace ? turnReviews(events) : [];
  const results = new Map<string, OperatorSurface>();
  for (const { kind, data } of events) {
    if (kind === "surface" && isSurface(data) && !["github", "compute", "storage"].includes(data.kind)) results.set(surfaceKey(data), data);
  }
  for (const review of reviews) results.delete(surfaceKey(review));
  const surfaces = [...results.values()];
  return <section className={styles.turn} aria-label="Conversation turn" data-live={running}>
    {!hidePrompt ? <article className={styles.message} data-role="user">{message.senderName ? <span className={styles.messageSender}>{message.senderName}</span> : null}<div className={styles.messageText}>{message.content}</div><OperatorMessageContext surface={message.surface} conversations={conversations} />{message.attachments?.length ? <OperatorAttachments items={message.attachments} /> : null}</article> : null}
    {!userOnly ? <div className={styles.agentTurn}>
      {speaker}
      <div className={styles.operations} data-visible={running || activity.count > 0} aria-hidden={!running && !activity.count}>
        <div className={styles.activityLine} role="status" aria-live="polite">
          <button type="button" className={styles.workToggle} disabled={!activity.count} aria-expanded={activity.count ? expanded : undefined} aria-label={activity.count ? `${label}. ${expanded ? "Hide" : "Show"} action details` : undefined} onClick={() => setLog(value => value === "open" ? "closed" : "open")}>
            <MorphLabel text={label} shimmer={running} />
            <span className={styles.activityChevron} data-visible={activity.count > 0}><WorkspaceIcon className={styles.workChevron} name="chevron" width="12" height="12" /></span>
          </button>
        </div>
        <div className={styles.workLogReveal} data-open={expanded} aria-hidden={!expanded} inert={!expanded}><div className={styles.workLogClip}><div className={styles.workLog}>
          {log !== "unopened" && timeline.work.map(event => event.kind === "text" ? <ResponseText key={event.sequence} text={event.data.content} /> : <div key={String(event.data.callId)} className={styles.toolRow}>
            <span className={styles.toolIcon}>{event.data.status === "completed" ? <WorkspaceIcon name="check" width="12" height="12" /> : event.data.status === "failed" ? "!" : event.data.status === "running" && running ? <WorkspaceIcon name="activity" width="12" height="12" /> : "–"}</span>
            <span title={typeof event.data.name === "string" ? event.data.name : undefined}>{event.data.status === "handed_over" ? "Control handed over" : operatorToolLabel(event.data.name)}{event.data.status === "failed" ? <small> · Failed</small> : null}</span>
          </div>)}
        </div></div></div>
      </div>
      {!speaker || running || !answer?.content ? <ResponseText streaming={running} text={timeline.preamble?.data.content} /> : null}
      <ResponseText streaming={running} text={answer?.content ?? timeline.tail?.data.content} />
      {webSources.length ? <OperatorSources sources={webSources} /> : null}
      {inline}
      {reviewWorkspace && reviews.map(review => <ConversationReview
        key={`${reviewWorkspace}:${surfaceKey(review)}`}
        surface={review}
        workspaceId={reviewWorkspace}
        latest={!!latest}
        detailsOpen={openView === surfaceKey(review)}
        onDetails={() => onSelect(review)}
      />)}
      {[...new Set(events.filter(event=>event.kind==="extension_review"&&typeof event.data.reviewId==="string").map(event=>String(event.data.reviewId)))].map(id=><WrenActionReview key={id} id={id}/>)}
      {surfaces.some(surface=>surface.kind==="wren-extensions")?<WrenAppsCard discovery={appDiscoverySnapshot(events)} onOpen={(id,catalogSlug)=>onSelect({kind:"wren-extensions",id,catalogSlug})}/>:null}
      {surfaces.some(surface=>surface.kind!=="wren-extensions") ? <div className={styles.surfaces} aria-label="Results">{surfaces.filter(surface=>surface.kind!=="wren-extensions").map(surface => <button key={surfaceKey(surface)} onClick={() => onSelect(surface)}><WorkspaceIcon name={surface.kind === "file" || surface.kind === "repository-changes" ? "file" : "panel"} width="15" height="15" />{surfaceResultName(surface, resultEvents ?? events) ?? surface.path ?? surface.system ?? surfaceLabels[surface.kind]}</button>)}</div> : null}
    </div> : null}
  </section>;
}

// Keep a substantive activity readable, coalescing bursts to the newest phase.
function useActivityLabel(next: string, running: boolean) {
  const [label, setLabel] = useState(next);
  const displayedAt = useRef(0);
  useEffect(() => {
    if (!displayedAt.current) displayedAt.current = performance.now();
    if (label === next) return;
    const delay = running ? Math.max(0, 900 - (performance.now() - displayedAt.current)) : 0;
    const timer = setTimeout(() => { displayedAt.current = performance.now(); setLabel(next); }, delay);
    return () => clearTimeout(timer);
  }, [label, next, running]);
  return label;
}
