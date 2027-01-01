"use client";
import {CanterSelect} from "./canter-select";
import { Crown, Eye, SquareTerminal } from "@/components/ui-icons";
import {useRef,useState,type FormEvent,type ReactNode} from "react";
import {useRouter} from "next/navigation";
import {canterFetch} from "@/lib/canter-api";
import {useWrenResource,workBase,notifyWorkUpdate} from "@/lib/wren-work";
import type {WrenMember,WrenInvite} from "@/lib/wren-multiplayer";
import {useWorkspace} from "./workspace-context";
import styles from "./wren-members-panel.module.css";

const invitationRoles = [
  { value: "operator", label: "Operator", description: "Work with people and agents.", icon: <SquareTerminal size={17} aria-hidden /> },
  { value: "viewer", label: "Viewer", description: "View apps and activity only.", icon: <Eye size={17} aria-hidden /> },
];
const memberRoleOptions = [
  { value: "owner", label: "Owner", description: "Manage people and settings.", icon: <Crown size={17} aria-hidden /> },
  ...invitationRoles,
];

export function OrganizationPeople({workspaceId,description,settings=false}:{workspaceId:string;description?:ReactNode;settings?:boolean}){
 const {data,retry}=useWorkspace(),router=useRouter(),base=`${workBase(workspaceId)}/members`;
 const members=useWrenResource<{members:WrenMember[]}>(base);
 const [error,setError]=useState(""),[busy,setBusy]=useState(false),[link,setLink]=useState(""),[notice,setNotice]=useState("");
 const [email,setEmail]=useState(""),[role,setRole]=useState<"operator"|"viewer">("operator"),[sendEmail,setSendEmail]=useState(false);
 const [memberRoles,setMemberRoles]=useState<Record<string,string>>({});
 const pending=useRef<{signature:string;id:string}|null>(null);
 const me=members.data?.members.find(item=>item.accountId===data?.account.id),owner=me?.role==="owner",writer=!!me&&me.role!=="viewer";
 const invites=useWrenResource<{invites:WrenInvite[]}>(writer ? `${base}/invites` : "");
 // A full page may omit another owner. The server rechecks ownership on every change.
 const people = members.data?.members ?? [];
 const lastOwner = owner && people.length < 200 && !people.some(member => member.accountId !== me?.accountId && member.role === "owner");
 async function change(path:string,method="POST",body?:unknown){if(busy)return;setBusy(true);setError("");setNotice("");try{await canterFetch(path,{method,...(body?{body:JSON.stringify(body)}:{})});members.refresh();invites.refresh();retry();notifyWorkUpdate(workspaceId);setNotice("Saved.");}catch(cause){setError(cause instanceof Error?cause.message:"Couldn’t save this change.");}finally{setBusy(false);}}
 async function invite(event:FormEvent){event.preventDefault();if(busy||!writer)return;setBusy(true);setError("");setLink("");setNotice("");const signature=JSON.stringify({email:email.trim(),role,sendEmail});if(pending.current?.signature!==signature)pending.current={signature,id:`winvite_${crypto.randomUUID()}`};
 try{const result=await canterFetch<{invite:WrenInvite;token:string}>(`${base}/invites`,{method:"POST",body:JSON.stringify({id:pending.current.id,email:email.trim(),role,sendEmail,expiresHours:72})});if(result.token)setLink(`${location.origin}/join?invite=${encodeURIComponent(result.token)}`);setNotice(result.token?(sendEmail?"Invitation created and email queued.":"Invitation created. Share the link with the invited person."):"This invitation was already created. Its link is only shown once; check the previously shared link or revoke and create a new invitation.");pending.current=null;invites.refresh();}catch(cause){setError(cause instanceof Error?cause.message:"Couldn’t create the invitation.");}finally{setBusy(false);}}
 return <section className={styles.panel} aria-label="Organization people" data-settings={settings || undefined}>{!settings && <><h2>People</h2><p>{description??"People you invite can work in this organization."}</p></>}
 {members.loading?<p role="status">Loading people…</p>:null}{members.error?<p role="alert">{members.error} <button onClick={members.refresh}>Retry</button></p>:null}
 {members.data?.members.map(member => {
   const self = member.accountId === me?.accountId;
   const selected = memberRoles[member.accountId] ?? member.role;
   const path = base + "/" + encodeURIComponent(member.accountId);
   return <div className={styles.person} key={member.accountId}>
     <strong>{member.email}{self && " · you"}</strong>
     <span>{member.role}</span>
     {self && lastOwner && <p>To leave or change your role, give another member ownership first.</p>}
     {owner && !(self && lastOwner) && <details>
       <summary>Manage</summary>
       <form className={styles.roleForm} onSubmit={event => {
         event.preventDefault();
         if (selected !== member.role) void change(path, "PATCH", {role: selected});
       }}>
         <label>Organization role
           <CanterSelect ariaLabel={"Organization role for " + member.email} name="role" value={selected}
             onChange={value => setMemberRoles(current => ({ ...current, [member.accountId]: value }))}
             disabled={busy} options={memberRoleOptions} />
         </label>
         <button disabled={busy || selected === member.role}>Change role</button>
       </form>
       {!self && <>
         <details>
           <summary>Remove from organization</summary>
           <p>This revokes organization access and stops their standing work.</p>
           <button disabled={busy} onClick={() => void change(path, "DELETE")}>Remove {member.email}</button>
         </details>
         <details>
           <summary>Transfer ownership</summary>
           <p>Give this person ownership. You will become an operator.</p>
           <button disabled={busy} onClick={() => void change(base + "/transfer", "POST", {accountId: member.accountId})}>Transfer to {member.email}</button>
         </details>
       </>}
     </details>}
   </div>;
 })}
 {writer?<details><summary>Invite someone</summary><form onSubmit={invite}><label>Email<input type="email" autoComplete="off" disabled={busy} required maxLength={254} value={email} onChange={event=>setEmail(event.target.value)}/></label><label>Role<CanterSelect ariaLabel="Invitation role" value={role} onChange={value=>setRole(value==="viewer"?"viewer":"operator")} options={invitationRoles} disabled={busy}/></label><label className={styles.checkbox}><input type="checkbox" disabled={busy} checked={sendEmail} onChange={event=>setSendEmail(event.target.checked)}/>Send an invitation email</label><p>Expires in 3 days. They must sign in with this verified email.</p><button disabled={busy}>Create invitation</button></form></details>:null}
 {link?<div><label>Invitation link<input readOnly value={link} onFocus={event=>event.currentTarget.select()}/></label><button onClick={()=>void navigator.clipboard.writeText(link).then(()=>setNotice("Link copied.")).catch(()=>setError("Select the link to copy it manually."))}>Copy link</button></div>:null}
 {writer?<details><summary>Invitations</summary>{invites.data?.invites.length===0&&<p>No invitations yet.</p>}{invites.error?<p role="alert">{invites.error} <button onClick={invites.refresh}>Retry</button></p>:null}{invites.data?.invites.map(item=><div className={styles.person} key={item.id}><strong>{item.email}</strong><span>{item.role} · {item.state}</span><small>Expires {new Date(item.expiresAt).toLocaleString()}</small>{item.state==="pending"&&(owner||item.inviterId===data?.account.id)?<button disabled={busy} onClick={()=>void change(`${base}/invites/${encodeURIComponent(item.id)}/revoke`)}>Revoke invitation</button>:null}</div>)}</details>:null}
 {me && !lastOwner?<details><summary>Leave organization</summary><p>You will lose access to this organization and its work. The last owner must transfer ownership first.</p><button disabled={busy} onClick={async()=>{setBusy(true);try{await canterFetch(`${base}/leave`,{method:"POST"});router.push("/app");router.refresh();retry();}catch(cause){setError(cause instanceof Error?cause.message:"Couldn’t leave.");}finally{setBusy(false);}}}>Leave organization</button></details>:null}
 {notice?<p role="status">{notice}</p>:null}{error?<p role="alert">{error}</p>:null}
 </section>;
}
