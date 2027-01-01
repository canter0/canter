import { redirect } from "next/navigation";

// Keep saved links working without a second product catalog.
export default function ProductsPage() {
  redirect("/app/settings/products");
}
