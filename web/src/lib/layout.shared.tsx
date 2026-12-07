import type { BaseLayoutProps } from "fumadocs-ui/layouts/shared";

export function baseOptions(): BaseLayoutProps {
  return {
    nav: {
      title: (
        <>
          <span className="wordmark" style={{ color: "#fff", fontSize: "1.15rem" }}>canter</span>
          <span style={{ color: "var(--color-fd-muted-foreground)", fontSize: "0.85rem" }}>docs</span>
        </>
      ),
      url: "/docs",
    },
    links: [
      { text: "Home", url: "/" },
      { text: "Pricing", url: "/pricing" },
      { text: "Sandbox cost", url: "/sandboxes/cost" },
      { text: "Sign in", url: "/sign-in" },
    ],
    githubUrl: "https://github.com/canter0/canter",
    themeSwitch: { enabled: false },
  };
}
