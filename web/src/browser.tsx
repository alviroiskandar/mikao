import { createRoot, hydrateRoot } from "react-dom/client";

import { App } from "./App";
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
if (root.hasChildNodes()) {
  hydrateRoot(root, <App view={view} counts live />);
} else {
  createRoot(root).render(<App view={view} counts live />);
}
