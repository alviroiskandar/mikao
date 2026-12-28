import type { Page } from "../src/pagedata.gen";

/** At least one example of every page; the tests render each of them. */
const examples: { [N in Page["name"]]: Extract<Page, { name: N }>["data"][] } =
  {
    front: [{}],
    "not-found": [{}],
    "server-error": [{}],
  };

export const pages = Object.entries(examples).flatMap(([name, list]) =>
  list.map((data) => ({ name, data }) as Page),
);
