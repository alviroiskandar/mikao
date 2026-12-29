import type { Account, Note } from "../pagedata.gen";

/** Where a note is that was written on some server, by its ActivityPub ID. */
interface Place {
  host: string;
  id: string;
  /** Its author, if the ID tells. */
  username?: string | undefined;
  userId?: string | undefined;
}

/** The forms are those of Misskey, and the two of Mastodon. */
const forms =
  /^\/(?:notes\/([A-Za-z0-9]+)|users\/([^/]+)\/statuses\/(\d+)|ap\/users\/(\d+)\/statuses\/(\d+))$/;

const hostOf = ({ address }: Pick<Account, "address">) =>
  address.slice(address.lastIndexOf("@") + 1);

/**
 * Says where a note comes from that a page of an account shows, or nothing if
 * that is unknown. What another server says of it need not be true.
 */
function placeOf(note: Note, page: Pick<Account, "address">): Place | null {
  if (!note.uri) {
    // Misskey does not name its own notes.
    return note.author.host === "" ? { host: hostOf(page), id: note.id } : null;
  }
  const url = URL.parse(note.uri);
  const parts = url && forms.exec(url.pathname);
  if (!parts) return null;
  const [, id, username, idOfName, userId, idOfUser] = parts;
  return {
    host: url.host,
    id: id ?? idOfName ?? idOfUser ?? "",
    username,
    userId,
  };
}

/** Names a note for all accounts, wherever a copy of it shows. */
export const nameOf = (host: string, id: string) => `${host} ${id}`;

/** Returns the name of a note on a page of an account, or null. */
export function nameOn(note: Note, page: Pick<Account, "address">) {
  const place = placeOf(note, page);
  return place && nameOf(place.host, place.id);
}
export const nameIn = (page: Pick<Account, "address">, id: string) =>
  nameOf(hostOf(page), id);

/**
 * Returns which of the reader's accounts has most likely written a note, or
 * null. It goes by what the page has, so mikao looks again before it deletes
 * anything.
 */
export function writerOf(
  note: Note,
  page: Account,
  all: Account[],
): Account | null {
  const place = placeOf(note, page);
  if (place === null) return null;
  const { userId, username = note.author.username } = place;
  return (
    all.find((account) => {
      if (hostOf(account) !== place.host) return false;
      if (userId !== undefined) return account.userId === userId;
      const name = account.address.slice(0, account.address.lastIndexOf("@"));
      return name.toLowerCase() === username.toLowerCase();
    }) ?? null
  );
}
