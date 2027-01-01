import Link from "next/link";
import { ArrowLeft, Unlink2 } from "@/components/ui-icons";
import styles from "./unavailable-resource.module.css";

const destinations = {
  App: ["/app/system", "Back to apps"],
  Sandbox: ["/app/sandboxes", "Back to sandboxes"],
  Conversation: ["/app", "Back to Home"],
  Task: ["/app/changes", "View activity"],
} as const;

export function UnavailableResource({ kind }: { kind: keyof typeof destinations }) {
  const [href, label] = destinations[kind];
  return (
    <section className={styles.empty}>
      <Unlink2 size={26} strokeWidth={1.5} aria-hidden />
      <div role="status">
        <h1>{kind} unavailable</h1>
        <p>We couldn’t find this {kind.toLowerCase()} in the current organization.</p>
      </div>
      <Link href={href}><ArrowLeft size={15} aria-hidden />{label}</Link>
    </section>
  );
}
