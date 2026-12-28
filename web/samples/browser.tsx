import { hydrateRoot } from "react-dom/client";

import "../src/style.css";
import { samples } from "./notes";
import { Samples } from "./Samples";

hydrateRoot(
  document.getElementById("root") as Element,
  <Samples samples={samples(`${location.origin}/media`)} />,
);
