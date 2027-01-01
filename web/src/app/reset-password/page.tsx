import type { Metadata } from "next";
import { AuthForm } from "@/components/auth-form";
import { LoginShell } from "@/components/login-shell";
export const metadata: Metadata = { title: "Reset password" };
export default async function ResetPasswordPage({ searchParams }: { searchParams: Promise<{ next?: string | string[] }> }) {
  const { next } = await searchParams;
  return (
    <LoginShell title="Reset your password" description="Verify your email to recover access">
      <AuthForm mode="reset-password" next={typeof next === "string" ? next : ""} />
    </LoginShell>
  );
}
