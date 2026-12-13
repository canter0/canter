"use client";

import { useEffect, useRef, useState } from "react";
import { Check, ChevronDown, ChevronUp, Link2, Search } from "lucide-react";
import { CanterAPIError, canterFetch } from "@/lib/canter-api";
import { ciLogCollectionNotice, type CILogCollection } from "@/lib/ci";
import ci from "./ci.module.css";

type LogPage = {
  lines: { offset: number; stream: string; text: string }[];
  previous?: number;
  next?: number;
  matches: number;
  match?: number;
  matchOffset?: number;
  truncated: boolean;
};

export function CiLogReader({ workspaceId, endpoint, anchor, active, collection, githubURL, onAnchor }: {
  workspaceId: string;
  endpoint: string;
  anchor?: number;
  active: boolean;
  collection?: CILogCollection | null;
  githubURL: string | null;
  onAnchor: (offset: number) => void;
}) {
  const [page, setPage] = useState<LogPage | null>(null);
  const [query, setQuery] = useState("");
  const [match, setMatch] = useState(0);
  const [error, setError] = useState("");
  const [copied, setCopied] = useState(false);
  const [retry, setRetry] = useState(0);
  const scrollBox = useRef<HTMLDivElement>(null);
  const queryTooLong = new TextEncoder().encode(query).length > 256;
  const collectionState = collection?.state;
  const collectionTruncated = collection?.truncated === true;

  useEffect(() => {
    const controller = new AbortController();
    if (queryTooLong) return;
    const timer = window.setTimeout(() => {
      const params = new URLSearchParams({ offset: String(anchor ?? 0) });
      if (query) {
        params.set("q", query);
        params.set("match", String(match));
      }
      void canterFetch<LogPage>(`${endpoint}?${params}`, { signal: controller.signal }).then(result => {
        if (controller.signal.aborted) return;
        setPage(result);
        setError("");
      }).catch(cause => {
        if (controller.signal.aborted) return;
        if (cause instanceof CanterAPIError && [401, 403, 404].includes(cause.status)) {
          setPage(null);
        }
        setError(cause instanceof Error ? cause.message : "Couldn’t load retained output.");
      });
    }, query ? 180 : 0);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [endpoint, anchor, query, match, queryTooLong, retry, collectionState, collectionTruncated]);

  const highlighted = page?.matchOffset ?? anchor;
  useEffect(() => {
    const box = scrollBox.current;
    const row = box?.querySelector<HTMLElement>(`[data-offset="${highlighted}"]`);
    if (box && row && (row.offsetTop < box.scrollTop || row.offsetTop + row.offsetHeight > box.scrollTop + box.clientHeight)) {
      box.scrollTop = row.offsetTop;
    }
  }, [highlighted]);

  function movePage(target: number) {
    setQuery("");
    setMatch(0);
    setCopied(false);
    onAnchor(target);
    if (scrollBox.current) scrollBox.current.scrollTop = 0;
  }

  function copyLink() {
    const url = new URL(window.location.href);
    url.searchParams.set("workspace", workspaceId);
    const line = highlighted ?? page?.lines[0]?.offset;
    if (line != null) url.searchParams.set("line", String(line));
    void navigator.clipboard.writeText(url.href).then(() => setCopied(true)).catch(() => {
      setError("Couldn’t copy the link.");
    });
  }

  const notice = ciLogCollectionNotice(collection);
  return <section className={ci.detailSection} aria-label="CI logs">
    <div className={ci.logToolbar}>
      <h2>Logs</h2>
      <label className={ci.search}>
        <Search size={14} aria-hidden="true" />
        <input type="search" aria-label="Search retained output" placeholder="Search logs…" value={query} maxLength={256} onChange={event => {
          setQuery(event.target.value);
          setMatch(0);
          setCopied(false);
        }} />
      </label>
      {query && !queryTooLong && <>
        <span className={ci.logCount} role="status">{page?.match == null ? "No matches" : `${page.match + 1} of ${page.matches}`}</span>
        <button type="button" className={ci.copyButton} aria-label="Previous match" disabled={!page?.match} onClick={() => { setMatch(match - 1); setCopied(false); }}><ChevronUp size={15} /></button>
        <button type="button" className={ci.copyButton} aria-label="Next match" disabled={page?.match == null || page.match + 1 >= page.matches} onClick={() => { setMatch(match + 1); setCopied(false); }}><ChevronDown size={15} /></button>
      </>}
      <button type="button" className={ci.copyButton} onClick={copyLink}>{copied ? <Check size={14} /> : <Link2 size={14} />}{copied ? "Copied" : "Copy link"}</button>
    </div>
    {queryTooLong && <p role="status" className={ci.logNotice}>Use a search of at most 256 bytes.</p>}
    {error && <p role="alert" className={ci.logNotice}>{page ? "Showing previously loaded output. " : ""}{error} <button type="button" className={ci.copyButton} onClick={() => setRetry(retry + 1)}>Retry</button></p>}
    {page?.lines.length ? <>
      <div ref={scrollBox} className={`${ci.log} ${ci.logViewport}`} tabIndex={0} aria-label="Recorded log text">
        {page.lines.map((line, index) => <div key={line.offset} className={ci.logLine} data-offset={line.offset} data-current={highlighted === line.offset} data-stream={line.stream}>
          <button type="button" className={ci.lineAnchor} aria-label={`Select ${line.stream} line at byte ${line.offset}`} title={`${line.stream} · byte ${line.offset}`} onClick={() => movePage(line.offset)}>
            {page.lines[0].offset === 0 ? index + 1 : <Link2 size={12} aria-hidden="true" />}
          </button><span>{line.text.replace(/\n$/, "") || " "}</span>
        </div>)}
      </div>
      {(page.previous != null || page.next != null) && <div className={ci.logToolbar}>
        <button type="button" className={ci.copyButton} disabled={page.previous == null} onClick={() => movePage(page.previous!)}>Earlier output</button>
        <button type="button" className={ci.copyButton} disabled={page.next == null} onClick={() => movePage(page.next!)}>Later output</button>
      </div>}
    </> : null}
    {collectionTruncated || page?.truncated ? <p role="status" className={ci.logNotice}>Canter retains up to 1 MiB of job output. {githubURL ? <a href={githubURL} target="_blank" rel="noreferrer">Open the job on GitHub</a> : null}</p> :
      <p role="status" className={ci.logNotice}>{notice ?? (active ? "GitHub output is collected after the job finishes." : page?.lines.length ? "Retained output available." : page ? "No retained output is available." : "Loading retained output…")}</p>}
  </section>;
}
