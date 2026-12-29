import { createRoot, hydrateRoot } from "react-dom/client";

import { App } from "./App";
import { loadColumns } from "./advanced/ColumnsPage";
import { loadLatex } from "./notes/Formula";
import type { View } from "./pagedata.gen";
import "./style.css";

function element(id: string): HTMLElement {
  const found = document.getElementById(id);
  if (found === null) throw new Error(`no element #${id}`);
  return found;
}

const view: View = JSON.parse(element("view").textContent);
const root = element("root");
// Go leaves the root empty if the renderer gave no answer.
if (view.page.name === "columns") await loadColumns();
if (root.hasChildNodes()) {
  // The first rendering has to be the same as the renderer's.
  if (root.querySelector(".formula")) await loadLatex();
  hydrateRoot(root, <App view={view} counts live ahead />);
} else {
  createRoot(root).render(<App view={view} counts live ahead />);
}
