import { PagedNotes } from "../notes/PagedNotes";
import type { UserProfile as Data } from "../pagedata.gen";
import { ProfileHeader, useProfile } from "../users/ProfileHeader";
import { UserNavigation } from "../users/UserNavigation";
import { useWords } from "../words";

export function UserProfile({ data }: { data: Data }) {
  const { notes, withReplies, first } = data;
  const [profile, changed] = useProfile(data.profile);
  const words = useWords();
  const end = withReplies ? "/with-replies" : "";
  return (
    <>
      <ProfileHeader profile={profile} changed={changed} />
      <UserNavigation
        profile={profile}
        shown={withReplies ? "with-replies" : "notes"}
      />
      <PagedNotes
        page={notes}
        first={first}
        path={`/users/${profile.acct}${end}`}
        source={`/users/${encodeURIComponent(profile.user.id)}/notes${end}`}
        empty={
          profile.relation?.blocked
            ? `This user blocks the account, so the server shows none of their ${words.note}s.`
            : `There are no ${words.note}s yet.`
        }
      />
    </>
  );
}
