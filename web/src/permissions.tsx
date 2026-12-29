import type { Permission, Permissions, Software } from "./pagedata.gen";

/** What mikao needs each permission for; docs/design section 4. */
const uses: Record<Permission, string> = {
  "read:account": "see the account and its timelines",
  "read:following": "see follow requests",
  "read:notifications": "see notifications",
  "write:drive": "upload files",
  "write:following": "follow and unfollow",
  "write:notes": "post, renote and delete notes",
  "write:notifications": "mark notifications as read",
  "write:reactions": "react to notes",
  "write:votes": "vote in polls",
};

/** What is said in other words for some servers. */
const usesOn: Partial<Record<Software, Partial<Record<Permission, string>>>> = {
  mastodon: {
    "write:drive": "attach files",
    "write:following": "follow, unfollow and answer follow requests",
    "write:notes": "post, boost and delete posts",
    "write:reactions": "favourite posts",
  },
};

/** Every permission that an access token for mikao should have. */
export const permissions = Object.keys(uses) as Permission[];

/** Says what an access token does not allow, or nothing if all is well. */
export function PermissionProblems({
  missing,
  unknown,
  software,
}: Permissions & { software: Software }) {
  return (
    <>
      {missing.length > 0 && (
        <>
          <p>The access token does not allow mikao to:</p>
          <List of={missing} on={software} />
        </>
      )}
      {unknown.length > 0 && (
        <>
          <p>
            The server did not tell whether mikao may do this. Check the account
            again later.
          </p>
          <List of={unknown} on={software} />
        </>
      )}
    </>
  );
}

function List({ of, on }: { of: Permission[]; on: Software }) {
  return (
    <ul>
      {of.map((permission) => (
        <li key={permission}>
          {usesOn[on]?.[permission] ?? uses[permission]}{" "}
          <small>({permission})</small>
        </li>
      ))}
    </ul>
  );
}
