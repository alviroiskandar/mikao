import { Link } from "../Link";
import { useAccountPages } from "../notes/account";
import type { Profile } from "../pagedata.gen";
import { useWords } from "../words";

export type Part = "notes" | "with-replies" | "followers" | "following";

interface Props {
  profile: Profile;
  shown: Part;
}

/** Leads to the parts of a user. */
export function UserNavigation({ profile, shown }: Props) {
  const { user } = profile;
  const words = useWords();
  const base = useAccountPages().user(user.username, user.host);
  const parts: [Part, string, string][] = [
    ["notes", base, `${words.Note}s (${profile.notesCount})`],
    ["with-replies", `${base}/with-replies`, "With replies"],
    [
      "followers",
      `${base}/followers`,
      labelOf("Followers", profile.followersCount),
    ],
    [
      "following",
      `${base}/following`,
      labelOf("Following", profile.followingCount),
    ],
  ];
  return (
    <nav className="sections" aria-label="This user">
      {parts.map(([part, href, label]) => (
        <Link
          key={part}
          href={href}
          aria-current={part === shown ? "page" : undefined}
        >
          {label}
        </Link>
      ))}
    </nav>
  );
}

const labelOf = (what: string, count: number | null) =>
  count === null ? `${what} (hidden)` : `${what} (${count})`;
