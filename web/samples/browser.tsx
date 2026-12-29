import { hydrateRoot } from "react-dom/client";

import { provideLatex } from "../src/notes/Formula";
import * as latex from "../src/notes/latex";
import "../src/style.css";
import { samples } from "./notes";
import { Samples } from "./Samples";

provideLatex(latex);
hydrateRoot(
  document.getElementById("root") as Element,
  <Samples samples={samples(`${location.origin}/media`)} />,
);
