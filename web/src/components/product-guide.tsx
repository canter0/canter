import Link from "next/link";
import type { InfraWorkload } from "@/lib/pricing-estimate";
import { QuestionList } from "./landing-faq";
import { ArrowRight } from "./ui-icons";
import styles from "./public-product.module.css";

const guides = {
  sandboxes: {
    title: "Your first sandbox",
    action: "Open Sandboxes",
    questions: [
      {
        question: "Can I start without a repository?",
        answer: "Yes. Name a sandbox in Studio and choose a Linux machine. Start with a blank workspace, or attach a repository in Chat and ask your agent to run its tests.",
        href: "/docs/sandboxes/computers", link: "Working in a sandbox",
      },
      {
        question: "What happens when it sleeps?",
        answer: "Your files and installed packages stay on disk. Wake the sandbox to use them again. Compute charges pause while it sleeps, and storage is billed separately.",
        href: "/docs/sandboxes/sizes-and-billing", link: "Sizes and billing",
      },
      {
        question: "Can I reuse my setup?",
        answer: "Install your tools once, then save the environment as a template. New sandboxes start with their own copy of that setup.",
        href: "/docs/sandboxes/saved-environments", link: "Saved environments",
      },
      {
        question: "How do I test several versions at once?",
        answer: "Give each version its own worker in a Super Sandbox batch. Set how many can run at once and inspect each worker’s logs separately.",
        href: "/docs/sandboxes/super-sandboxes", link: "Parallel runs",
      },
    ],
  },
  ci: {
    title: "Your first workflow",
    action: "Open CI",
    questions: [
      {
        question: "Which repositories can I connect?",
        answer: "The CI pilot supports personal GitHub repositories. A workspace owner connects the GitHub App and chooses which repositories it can access. Organization installations aren’t supported yet.",
        href: "/docs/ci/setup", link: "Connect GitHub",
      },
      {
        question: "Can I move a single job?",
        answer: "Yes. Copy the runner line above into the job you want to try. The rest of the workflow keeps its existing runners.",
        href: "/docs/ci/setup", link: "See a workflow example",
      },
      {
        question: "What’s installed on the runner?",
        answer: "Both sizes run Ubuntu 24.04 on x64. Add steps for the tools and versions your project needs, including any you relied on GitHub to preinstall.",
        href: "/docs/ci/runners", link: "Compare runners",
      },
      {
        question: "What if a job takes more than an hour?",
        answer: "Jobs stop after an hour by default. In eligible workspaces, an owner can enable paid runtime and set a monthly cap. A 75-minute job uses 15 paid minutes.",
        href: "/docs/ci/runners", link: "How runtime is billed",
      },
    ],
  },
  vps: {
    title: "Your first server",
    action: "Open VPS",
    questions: [
      {
        question: "How do I pair my computer?",
        answer: "Choose a size and region in Studio. Run the pairing command on the computer you’ll use to manage the server, then confirm the code in your browser. Pairing gives that computer administrator access.",
        href: "/docs/get-started/installation", link: "Install the Canter CLI",
      },
      {
        question: "When does billing start?",
        answer: "Pairing is free. Review the available machine and its exact price before approving it. Billing starts at approval and continues until Canter verifies deletion, even if you stop the server.",
        href: "/docs/vps", link: "Server sizes and pricing",
      },
      {
        question: "Can I host an app with a database?",
        answer: "Yes. Ask Canter to draft a deployment with a web service, Postgres and a public HTTPS endpoint. You review the resources and cost before the first release.",
        href: "/docs/vps/deployments", link: "Deploy an app",
      },
      {
        question: "How do I roll back a release?",
        answer: "For an app deployed through Canter, check the logs and health checks for each version. Choose an earlier release and review the rollback before applying it.",
        href: "/docs/vps/updates", link: "Updates and rollback",
      },
    ],
  },
};

export function ProductGuide({ kind }: { kind: InfraWorkload }) {
  const { title, action, questions } = guides[kind];
  return (
    <section className={styles.guide} aria-labelledby="guide-title">
      <div>
        <h2 id="guide-title">{title}</h2>
        <Link href={`/app/${kind}`}>{action} <ArrowRight size={17} /></Link>
      </div>
      <QuestionList items={questions} showFirst />
    </section>
  );
}
