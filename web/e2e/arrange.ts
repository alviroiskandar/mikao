import { expect, type Page } from "@playwright/test";

/**
 * Stores columns for accounts, given in the order in which they were connected.
 * Each text is a place, such as "a:0:home" or "a:0:home,b:1:home" for a stack:
 * the id of the column, the number of the account and what it shows.
 */
export async function arrange(page: Page, ...places: string[]) {
  const view = await (await page.request.get("/api/v1/pages/accounts")).json();
  const answer = await page.request.put("/api/v1/me/columns", {
    headers: { Origin: new URL(page.url()).origin },
    data: {
      version: 0,
      quiet: [],
      places: places.map((place) => ({
        width: 340,
        columns: place.split(",").map((text, _, { length }) => {
          const [id, account, kind] = text.split(":");
          const connection = view.accounts[Number(account)]?.id;
          return { id, connection, kind, user: "", share: 12 / length };
        }),
      })),
    },
  });
  expect(answer.status()).toBe(200);
}

export const column = (page: Page, id: string) =>
  page.locator(`[data-column="${id}"]`);
