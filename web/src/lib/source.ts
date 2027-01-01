import { defineDocs } from "fumadocs-mdx/macro";
import { loader } from "fumadocs-core/source";
import * as icons from "@/components/ui-icons";
import { createElement } from "react";

const docs = defineDocs({
  dir: "content/docs",
});

export const source = loader({
  baseUrl: "/docs",
  source: docs.toFumadocsSource(),
  icon(icon) {
    if (!icon) return;
    if (Object.hasOwn(icons, icon)) return createElement(icons[icon as keyof typeof icons]);
  },
});
