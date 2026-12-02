import { CanterAPIError } from "@/lib/canter-api";
import { serverCanterFetch } from "@/lib/server-auth";
import { redirect } from "next/navigation";

export default async function CheckoutReturnPage({ searchParams }: { searchParams: Promise<{ attempt?: string; checkout?: string }> }) {
  const { attempt, checkout } = await searchParams;
  if (typeof attempt !== "string" || !/^chk_[a-zA-Z0-9_-]{1,60}$/.test(attempt) || (checkout !== "complete" && checkout !== "canceled")) {
    redirect("/app/billing?view=plans");
  }

  let workspaceId: string;
  try {
    ({ workspaceId } = await serverCanterFetch<{ workspaceId: string }>(`/billing/checkout-return/${attempt}`));
  } catch (cause) {
    if (cause instanceof CanterAPIError && cause.status === 401) {
      const next = "/billing/return?" + new URLSearchParams({ attempt, checkout });
      redirect("/sign-in?" + new URLSearchParams({ next }));
    }
    if (cause instanceof CanterAPIError && [403, 404].includes(cause.status)) {
      redirect("/app/billing?checkout=unavailable");
    }
    throw cause;
  }
  redirect("/app/billing?" + new URLSearchParams({ workspace: workspaceId, checkout }));
}
