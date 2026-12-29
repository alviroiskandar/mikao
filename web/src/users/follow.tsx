import { Check, UserRoundMinus, UserRoundPlus, X } from "lucide-react";
import { accountApi, useAccounts } from "../accounts";
import { ApiError, send } from "../api";
import { ActionButton, ConfirmButton } from "../Form";
import { useNavigate } from "../Link";
import { NeedsApproval, useLacks } from "../NeedsApproval";
import type { FollowChange, Profile } from "../pagedata.gen";
import { useWords } from "../words";

interface FollowProps {
  profile: Profile;
  /** Gets the profile as it is after a change. */
  changed: (profile: Profile) => void;
}

/** Follows a user, or stops to. The page shows what it led to. */
export function FollowButton({ profile, changed }: FollowProps) {
  const { current } = useAccounts();
  const { reload } = useNavigate();
  const { note } = useWords();
  const needsApproval = useLacks("write:following");
  const { user, acct, relation, locked } = profile;
  if (!current?.can.follow || relation === null) return null;
  // Nothing that the server would refuse in any case is offered.
  const cannotBegin =
    relation.blocking ||
    relation.blocked ||
    relation.serverBlocked === true ||
    (profile.moved && !current.can.followsMoved);
  if (cannotBegin && !relation.following && !relation.requested) return null;
  if (needsApproval) return <NeedsApproval to="follow or unfollow" />;

  const change = async (method: "POST" | "DELETE", what: string) => {
    const path = `/users/${encodeURIComponent(user.id)}/${what}`;
    try {
      const after = await send<FollowChange>(
        method,
        accountApi(current) + path,
      );
      // It was changed, but how it is now has to be asked for again.
      if (after.profile === null) reload();
      else changed(after.profile);
    } catch (error) {
      if (error instanceof ApiError && error.code === "outcome_unknown") {
        reload();
      }
      throw error;
    }
  };

  // The keys keep the message of one button from showing at another.
  if (relation.following) {
    return (
      <ConfirmButton
        key="unfollow"
        label="Unfollow"
        icon={<UserRoundMinus />}
        question={`Unfollow @${acct}?`}
        action={() => change("DELETE", "follow")}
      >
        <p>
          {current.address} no longer gets their {note}s in its home timeline.
          {locked && " To follow them again, it has to ask them."}
        </p>
      </ConfirmButton>
    );
  }
  if (relation.requested) {
    return (
      <ActionButton
        key="cancel"
        action={() => change("DELETE", "follow-request")}
      >
        <X />
        Cancel request
      </ActionButton>
    );
  }
  return (
    <ActionButton
      key="follow"
      className="main-button"
      action={() => change("POST", "follow")}
    >
      <UserRoundPlus />
      {locked ? "Ask to follow" : "Follow"}
    </ActionButton>
  );
}

export type Answer = "accept" | "reject";

interface AnswerProps {
  userId: string;
  acct: string;
  answered: (answer: Answer) => void;
}

/** Answers a user who asks to follow the account. */
export function AnswerButtons({ userId, acct, answered }: AnswerProps) {
  const { current } = useAccounts();
  const needsApproval = useLacks("write:following");
  if (needsApproval) return <NeedsApproval to="answer" />;
  async function answer(how: Answer) {
    if (current === null) return;
    const path = `/follow-requests/${encodeURIComponent(userId)}/${how}`;
    await send("POST", accountApi(current) + path);
    answered(how);
  }
  return (
    <span className="actions">
      <ActionButton
        className="main-button"
        action={() => answer("accept")}
        title={`Accept @${acct}`}
      >
        <Check />
        Accept
      </ActionButton>
      <ConfirmButton
        label="Reject"
        icon={<X />}
        question={`Reject the request of @${acct}?`}
        action={() => answer("reject")}
      >
        <p>They can ask again.</p>
      </ConfirmButton>
    </span>
  );
}
