import Link from "next/link";
import { JsonLd } from "./json-ld";
import { LandingFAQChat } from "./landing-faq-chat";
import { WorkspaceIcon } from "./workspace-icon";
import styles from "./landing-faq.module.css";

const questions = [
  {
    question: "Can I deploy a GitHub repo I already have?",
    answer: "Yes. Connect GitHub in your Canter workspace, choose the repository, and review the resources in the deployment plan before approving it.",
    href: "/docs/vps/deployments",
    link: "Read the deployment guide",
  },
  {
    question: "Can I run my app and Postgres together?",
    answer: "Yes. A Canter System can describe your web service, its Postgres database, and a public HTTPS endpoint together. You review the resources as one deployment plan.",
    href: "/vps",
    link: "Explore app hosting",
  },
  {
    question: "What can my agent change without my approval?",
    answer: "A connected agent can inspect the resources it has access to and draft changes. Canter only applies a change after you approve it or it fits a policy you’ve already set.",
    href: "/docs/general/authority",
    link: "Read how agent approvals work",
  },
  {
    question: "Do I have to rewrite my GitHub Actions workflows?",
    answer: "No. Try a manual job in a connected personal repository first. The first hour of each Canter job is included. Longer jobs require paid execution in CI settings. Access is limited.",
    href: "/ci",
    link: "Explore CI runners",
  },
];

const faqJsonLd = {
  "@context": "https://schema.org",
  "@type": "FAQPage",
  mainEntity: questions.map(({ question, answer }) => ({
    "@type": "Question",
    name: question,
    acceptedAnswer: { "@type": "Answer", text: answer },
  })),
};

export function LandingFAQ() {
  return (
    <section className={styles.section} id="faq" aria-labelledby="faq-title">
      <JsonLd data={faqJsonLd} />
      <h2 id="faq-title">Frequently asked questions</h2>
      <QuestionList items={questions} />
      <LandingFAQChat />
    </section>
  );
}

export function QuestionList({ items, showFirst = false }: {
  items: typeof questions; showFirst?: boolean;
}) {
  return (
    <div className={styles.questions}>
      {items.map(({ question, answer, href, link }, i) => (
        <details key={question} open={showFirst && i === 0}>
          <summary>{question}<WorkspaceIcon name="plus" width={20} height={20} /></summary>
          <div className={styles.expanded}>
            <p>{answer}</p>
            <Link href={href} className={styles.source}>{link}<WorkspaceIcon name="external" width={14} height={14} /></Link>
          </div>
        </details>
      ))}
    </div>
  );
}
